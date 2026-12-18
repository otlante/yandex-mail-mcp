package tools

import (
	"fmt"
	"math"

	"github.com/Tillman32/mcp-email/internal/email"
)

type TrashEmailTool struct {
	manager *email.Manager
}

func (t *TrashEmailTool) Name() string { return "trash_email" }

func (t *TrashEmailTool) Description() string {
	return "Move one email to the account's Trash folder. Use account_name, folder_path, uid and uid_validity from search_emails. Use only when the user requests deletion."
}

func (t *TrashEmailTool) InputSchema() map[string]interface{} {
	return map[string]interface{}{
		"type":     "object",
		"required": []string{"account_name", "folder_path", "uid", "uid_validity"},
		"properties": map[string]interface{}{
			"account_name": map[string]interface{}{"type": "string"},
			"folder_path":  map[string]interface{}{"type": "string"},
			"uid":          map[string]interface{}{"type": "integer", "minimum": 1, "maximum": uint64(math.MaxUint32)},
			"uid_validity": map[string]interface{}{"type": "integer", "minimum": 1, "maximum": uint64(math.MaxUint32)},
		},
	}
}

func (t *TrashEmailTool) Execute(params map[string]interface{}) (interface{}, error) {
	account, _ := params["account_name"].(string)
	folder, _ := params["folder_path"].(string)
	uid, uidOK := params["uid"].(float64)
	validity, validityOK := params["uid_validity"].(float64)
	if account == "" || folder == "" || !uidOK || !validityOK ||
		uid < 1 || uid > math.MaxUint32 || math.Trunc(uid) != uid ||
		validity < 1 || validity > math.MaxUint32 || math.Trunc(validity) != validity {
		return nil, fmt.Errorf("provide the account, folder, UID and UID validity from search_emails")
	}
	trash, moved, err := t.manager.MoveToTrash(account, folder, uint32(validity), uint32(uid))
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{"moved": moved, "trash_folder": trash, "source_folder": folder}, nil
}
