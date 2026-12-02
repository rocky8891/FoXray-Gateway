package gateway

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestDeleteNodeBackup(t *testing.T) {
	base := t.TempDir()
	a, err := New(base, "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	first, err := a.createBackup("first", "manual")
	if err != nil {
		t.Fatal(err)
	}
	second, err := a.createBackup("second", "manual")
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("POST", "/api/backups/delete", nil)
	if _, err := a.postAPI(request, M{"id": "../nodes"}); err == nil {
		t.Fatal("invalid ID accepted")
	}
	result, err := a.postAPI(request, M{"id": first["id"]})
	if err != nil || obj(result)["ok"] != true || obj(result)["message"] != "已删除备份「first」。" {
		t.Fatalf("delete failed: %v, %v", result, err)
	}
	if _, err := os.Stat(filepath.Join(base, "private", "node-backups", str(first["id"])+".json")); !os.IsNotExist(err) {
		t.Fatalf("deleted backup still exists: %v", err)
	}
	rows := a.backups()
	if len(rows) != 1 || rows[0]["id"] != second["id"] {
		t.Fatalf("unexpected remaining backups: %v", rows)
	}
	if _, err := a.postAPI(request, M{"id": first["id"]}); err == nil {
		t.Fatal("missing backup accepted")
	}
}
