package gateway

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCreateNodeBackupTaskHistory(t *testing.T) {
	for _, fail := range []bool{false, true} {
		name, status := "saved", "success"
		if fail {
			name, status = "write failure", "error"
		}
		t.Run(name, func(t *testing.T) {
			a, _ := fixture(t)
			if fail {
				dir := filepath.Join(a.base, "private")
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "node-backups"), nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			r := httptest.NewRequest("POST", "/api/backups/create", nil)
			result, err := a.postAPI(r, M{"name": "测试备份"})
			jobID := str(obj(result)["id"])
			if err != nil || jobID == "" {
				t.Fatalf("job not submitted: %v", err)
			}
			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				for _, task := range a.taskCenterHistory("")["items"].([]M) {
					if task["id"] != jobID {
						continue
					}
					if task["status"] != status || task["group"] != "backup.create" {
						t.Fatalf("unexpected task: %v", task)
					}
					if rows := a.backups(); !fail && (len(rows) != 1 || rows[0]["id"] == jobID) {
						t.Fatal("backup file missing or reused as task ID")
					}
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			t.Fatal("task result was not persisted")
		})
	}
}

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
