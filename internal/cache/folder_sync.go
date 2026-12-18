package cache

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/Tillman32/mcp-email/pkg/types"
)

type FolderSync struct {
	UIDValidity uint32
	UIDNext     uint32
	Count       uint32
	Trash       bool
	Revision    int
}

func (s *Store) FolderState(folderID int) (FolderSync, error) {
	var state FolderSync
	err := s.cache.DB().QueryRow(`
		SELECT uid_validity, uid_next, message_count, is_trash, revision FROM folder_sync WHERE folder_id = ?
	`, folderID).Scan(&state.UIDValidity, &state.UIDNext, &state.Count, &state.Trash, &state.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return state, err
}

func (s *Store) SaveFolderSync(folderID int, previous, current FolderSync, emails []*types.Email, liveUIDs []uint32) error {
	tx, err := s.cache.DB().Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	result, err := tx.Exec(`
		INSERT INTO folder_sync (folder_id, uid_validity, uid_next, message_count, is_trash, revision)
		VALUES (?, ?, ?, ?, ?, 1)
		ON CONFLICT (folder_id) DO UPDATE SET
			uid_validity = excluded.uid_validity, uid_next = excluded.uid_next,
			message_count = excluded.message_count, is_trash = excluded.is_trash, revision = folder_sync.revision + 1
		WHERE folder_sync.revision = ?
	`, folderID, current.UIDValidity, current.UIDNext, current.Count, current.Trash, previous.Revision)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed != 1 {
		return fmt.Errorf("mail folder changed during synchronization, retry the search")
	}
	if previous.UIDValidity != current.UIDValidity {
		if _, err := tx.Exec("DELETE FROM emails WHERE folder_id = ?", folderID); err != nil {
			return err
		}
	}
	for _, email := range emails {
		if err := upsertEmail(tx, email); err != nil {
			return err
		}
	}
	if liveUIDs != nil {
		if err := removeMissingEmails(tx, folderID, current.UIDNext, liveUIDs); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func removeMissingEmails(tx *sql.Tx, folderID int, uidNext uint32, liveUIDs []uint32) error {
	live := make(map[uint32]bool, len(liveUIDs))
	for _, uid := range liveUIDs {
		live[uid] = true
	}
	rows, err := tx.Query("SELECT uid FROM emails WHERE folder_id = ? AND uid < ?", folderID, uidNext)
	if err != nil {
		return err
	}
	defer rows.Close()
	var missing []uint32
	for rows.Next() {
		var uid uint32
		if err := rows.Scan(&uid); err != nil {
			return err
		}
		if !live[uid] {
			missing = append(missing, uid)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, uid := range missing {
		if _, err := tx.Exec("DELETE FROM emails WHERE folder_id = ? AND uid = ?", folderID, uid); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) RemoveMovedEmail(accountID int, folder string, uidValidity, uid uint32) error {
	tx, err := s.cache.DB().Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`
		UPDATE folder_sync SET revision = revision + 1
		WHERE uid_validity = ? AND folder_id = (SELECT id FROM folders WHERE account_id = ? AND path = ?)
	`, uidValidity, accountID, folder); err != nil {
		return err
	}
	if _, err := tx.Exec(`
		DELETE FROM emails WHERE uid = ? AND folder_id = (
			SELECT f.id FROM folders f JOIN folder_sync s ON s.folder_id = f.id
			WHERE f.account_id = ? AND f.path = ? AND s.uid_validity = ?
		)
	`, uid, accountID, folder, uidValidity); err != nil {
		return err
	}
	return tx.Commit()
}
