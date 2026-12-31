package teamlog

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/pkg/localfile"
)

func TestReadProjectArchive(t *testing.T) {
	root := t.TempDir()
	const id = "ts_p_old"
	index := filepath.Join(root, "team", "session-index", id+".json")
	base := filepath.Join(root, "team", "projects", "project", "sessions", id)
	save := func(path string, value any) {
		t.Helper()
		if err := localfile.WriteJSONAtomic(path, value); err != nil {
			t.Fatal(err)
		}
	}
	save(index, "project")
	save(base+".json", Session{ID: id, WorkspaceID: "project", Status: "running", History: []team.FeedItem{{Text: "entry"}}})
	s, rows, next, err := ReadArchive(root, id, 0)
	if err != nil || s.Status != "archived" || next != 0 || len(rows) != 0 {
		t.Fatalf("metadata: %+v, %v", s, err)
	}
	line1 := `{"Turn":1,"Owner":true,"Event":{"Text":"已发出"}}` + "\n"
	line2 := `{"Turn":1,"Event":{"Text":"完成"}}` + "\n"
	if err := os.WriteFile(base+".jsonl", []byte(line1+line2+`{"Turn":`), 0600); err != nil {
		t.Fatal(err)
	}
	_, rows, next, err = ReadArchive(root, id, int64(len(line1)))
	if err != nil || len(rows) != 1 || rows[0].Event.Text != "完成" || next != int64(len(line1+line2)) {
		t.Fatalf("offset: %d, %+v, %v", next, rows, err)
	}
	if err := os.WriteFile(base+".jsonl", []byte("malformed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := ReadArchive(root, id, 0); err == nil {
		t.Fatal("invalid transcript accepted")
	}
	if feed, err := ArchiveHistory(root, id); err != nil || len(feed) != 1 || feed[0].Text != "entry" {
		t.Fatalf("history: %+v %v", feed, err)
	}
	if err := os.Remove(base + ".jsonl"); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{"ts_../other", "T-0001", "../ts_p_old"} {
		if IsSession(invalid) {
			t.Errorf("invalid archive id %s", invalid)
		}
	}
	if _, _, _, err := ReadArchive(root, id, -1); err == nil {
		t.Fatal("negative offset accepted")
	}
	save(base+".json", Session{ID: id, WorkspaceID: "another"})
	if _, _, _, err := ReadArchive(root, id, 0); err == nil {
		t.Fatal("mismatched project accepted")
	}
	save(index, "../other")
	if _, _, err := archiveBase(filepath.Join(root, "team"), id); err == nil || os.IsNotExist(err) {
		t.Fatalf("invalid project index: %v", err)
	}
}
