package email

import (
	"errors"
	"fmt"

	"github.com/sirupsen/logrus"

	"github.com/Tillman32/mcp-email/internal/cache"
	"github.com/Tillman32/mcp-email/internal/config"
	"github.com/Tillman32/mcp-email/pkg/types"
)

// Manager manages email operations
type Manager struct {
	accountManager *AccountManager
	store          *cache.Store
	config         *config.Config
	logger         *logrus.Logger
}

// NewManager creates a new email manager
func NewManager(cfg *config.Config, cacheStore *cache.Store, logger *logrus.Logger) (*Manager, error) {
	accountManager, err := NewAccountManager(cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create account manager: %w", err)
	}

	// Set loggers for all accounts
	for _, account := range accountManager.accounts {
		account.IMAP.SetLogger(logger)
		account.SMTP.SetLogger(logger)
	}

	return &Manager{
		accountManager: accountManager,
		store:          cacheStore,
		config:         cfg,
		logger:         logger,
	}, nil
}

// SyncAccount syncs emails from IMAP to cache for an account
func (m *Manager) SyncAccount(accountName string, folderName string) error {
	account, err := m.accountManager.GetAccount(accountName)
	if err != nil {
		return fmt.Errorf("account not found: %s", accountName)
	}
	if account == nil {
		return fmt.Errorf("account not found: %s", accountName)
	}

	// Get account ID
	accountID, err := m.store.GetAccountID(accountName)
	if err != nil {
		// Account not in cache, create it
		accountID, err = m.store.UpsertAccount(account.Config)
		if err != nil {
			return fmt.Errorf("failed to create account in cache: %w", err)
		}
	}

	folders, err := account.IMAP.ListFolders()
	if err != nil {
		return fmt.Errorf("failed to list folders: %w", err)
	}
	found := folderName == ""
	var syncErr error
	for _, folder := range folders {
		if folderName != "" && folderName != folder.Path {
			continue
		}
		found = true
		if err := m.syncFolder(account, accountID, folder); err != nil {
			syncErr = errors.Join(syncErr, fmt.Errorf("%s: %w", folder.Path, err))
		}
	}
	if !found {
		return fmt.Errorf("folder not found: %s", folderName)
	}
	return syncErr
}

// syncFolder syncs a single folder
func (m *Manager) syncFolder(account *Account, accountID int, folder types.Folder) error {
	status, err := account.IMAP.GetFolderStatus(folder.Path)
	if err != nil {
		return fmt.Errorf("failed to get folder status: %w", err)
	}

	if status.UidValidity == 0 || status.UidNext == 0 {
		return fmt.Errorf("server did not report UIDVALIDITY and UIDNEXT for %s", folder.Path)
	}
	folderID, err := m.store.UpsertFolder(accountID, folder.Name, folder.Path, int(status.Messages))
	if err != nil {
		return fmt.Errorf("failed to upsert folder: %w", err)
	}

	previous, err := m.store.FolderState(folderID)
	if err != nil {
		return err
	}
	current := cache.FolderSync{
		UIDValidity: status.UidValidity,
		UIDNext:     status.UidNext,
		Count:       status.Messages,
		Trash:       folder.Trash,
		Revision:    previous.Revision,
	}
	if previous == current {
		return nil
	}
	if previous.UIDValidity == current.UIDValidity && previous.UIDNext > current.UIDNext {
		return fmt.Errorf("mail folder changed during synchronization, retry the search")
	}
	var startUID uint32
	if previous.UIDValidity == current.UIDValidity {
		startUID = previous.UIDNext
	}
	emails, err := account.IMAP.fetchSelected(status, startUID)
	if err != nil {
		return fmt.Errorf("failed to fetch emails: %w", err)
	}

	for _, email := range emails {
		email.AccountID = accountID
		email.FolderID = folderID
	}

	var liveUIDs []uint32
	if startUID != 0 && uint64(previous.Count)+uint64(len(emails)) != uint64(current.Count) {
		liveUIDs, err = account.IMAP.selectedUIDs()
		if err != nil {
			return err
		}
	}
	return m.store.SaveFolderSync(folderID, previous, current, emails, liveUIDs)
}

func (m *Manager) MoveToTrash(accountName, folder string, uidValidity, uid uint32) (string, bool, error) {
	account, err := m.accountManager.GetAccount(accountName)
	if err != nil {
		return "", false, err
	}
	accountID, err := m.store.GetAccountID(accountName)
	if err != nil {
		return "", false, err
	}
	trash, moved, err := account.IMAP.moveToTrash(folder, uidValidity, uid)
	if err != nil {
		return "", false, err
	}
	if err := m.store.RemoveMovedEmail(accountID, folder, uidValidity, uid); err != nil {
		return trash, moved, fmt.Errorf("IMAP operation completed, but refreshing the local cache failed: %w", err)
	}
	return trash, moved, nil
}

// SendEmail sends an email
func (m *Manager) SendEmail(accountName string, msg *EmailMessage) error {
	account, err := m.accountManager.GetAccount(accountName)
	if err != nil {
		return fmt.Errorf("account not found: %s", accountName)
	}
	if account == nil {
		return fmt.Errorf("account not found: %s", accountName)
	}

	if err := account.SMTP.Send(msg); err != nil {
		return fmt.Errorf("failed to send email: %w", err)
	}

	return nil
}

// CreateDraft builds a raw message and stores it in the drafts folder via IMAP
// APPEND, flagged \Draft so it appears in the email client's Drafts folder.
func (m *Manager) CreateDraft(accountName, folder string, msg *EmailMessage) error {
	account, err := m.accountManager.GetAccount(accountName)
	if err != nil {
		return fmt.Errorf("account not found: %s", accountName)
	}
	if account == nil {
		return fmt.Errorf("account not found: %s", accountName)
	}

	raw := account.SMTP.BuildMessage(msg)
	if err := account.IMAP.SaveDraft(folder, raw); err != nil {
		return fmt.Errorf("failed to save draft: %w", err)
	}

	return nil
}

// ListDrafts returns all drafts from the given folder.
func (m *Manager) ListDrafts(accountName, folder string) ([]*types.Email, error) {
	account, err := m.accountManager.GetAccount(accountName)
	if err != nil {
		return nil, fmt.Errorf("account not found: %s", accountName)
	}
	if account == nil {
		return nil, fmt.Errorf("account not found: %s", accountName)
	}

	drafts, err := account.IMAP.FetchDrafts(folder)
	if err != nil {
		return nil, fmt.Errorf("failed to list drafts: %w", err)
	}

	return drafts, nil
}

// GetDraft returns a single draft by UID from the given folder.
func (m *Manager) GetDraft(accountName, folder string, uid uint32) (*types.Email, error) {
	account, err := m.accountManager.GetAccount(accountName)
	if err != nil {
		return nil, fmt.Errorf("account not found: %s", accountName)
	}
	if account == nil {
		return nil, fmt.Errorf("account not found: %s", accountName)
	}

	draft, err := account.IMAP.FetchEmailByUID(folder, uid)
	if err != nil {
		return nil, fmt.Errorf("failed to get draft: %w", err)
	}

	return draft, nil
}

// SendDraft sends a stored draft over SMTP and, by default, deletes it from the
// drafts folder once sent.
func (m *Manager) SendDraft(accountName, folder string, uid uint32, deleteAfterSend bool) error {
	account, err := m.accountManager.GetAccount(accountName)
	if err != nil {
		return fmt.Errorf("account not found: %s", accountName)
	}
	if account == nil {
		return fmt.Errorf("account not found: %s", accountName)
	}

	draft, err := account.IMAP.FetchEmailByUID(folder, uid)
	if err != nil {
		return fmt.Errorf("failed to get draft: %w", err)
	}

	// Resend the stored bytes as-is so attachments survive the round trip.
	// Rebuilding from parsed fields would silently drop them.
	raw, err := account.IMAP.FetchRawMessage(folder, uid)
	if err != nil {
		return fmt.Errorf("failed to fetch draft content: %w", err)
	}

	if err := account.SMTP.SendRaw(draft.Recipients, raw); err != nil {
		return fmt.Errorf("failed to send draft: %w", err)
	}

	if deleteAfterSend {
		if err := account.IMAP.DeleteEmailByUID(folder, uid); err != nil {
			return fmt.Errorf("draft sent but failed to delete it: %w", err)
		}
	}

	m.logger.WithFields(logrus.Fields{
		"account": accountName,
		"folder":  folder,
		"uid":     uid,
	}).Info("Sent draft")
	return nil
}

// DeleteDraft removes a draft from the drafts folder by UID.
func (m *Manager) DeleteDraft(accountName, folder string, uid uint32) error {
	account, err := m.accountManager.GetAccount(accountName)
	if err != nil {
		return fmt.Errorf("account not found: %s", accountName)
	}
	if account == nil {
		return fmt.Errorf("account not found: %s", accountName)
	}

	if err := account.IMAP.DeleteEmailByUID(folder, uid); err != nil {
		return fmt.Errorf("failed to delete draft: %w", err)
	}

	return nil
}

// Close closes all connections
func (m *Manager) Close() error {
	return m.accountManager.Close()
}

// GetAccount returns an account by name
func (m *Manager) GetAccount(name string) (*Account, error) {
	return m.accountManager.GetAccount(name)
}
