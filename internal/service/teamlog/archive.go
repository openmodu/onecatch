package teamlog

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/pkg/localfile"
)

// IsSession recognizes historical team session IDs. Team Hub uses T-… IDs.
func IsSession(id string) bool { return strings.HasPrefix(id, "ts_") && localfile.ValidID(id) }

const projectSessionPrefix = "ts_p_"

func archiveBase(root, id string) (base, project string, err error) {
	if !IsSession(id) {
		return "", "", errors.New("无效的团队会话")
	}
	if !strings.HasPrefix(id, projectSessionPrefix) {
		return filepath.Join(root, "sessions", id), "", nil
	}
	if err := localfile.ReadJSON(filepath.Join(root, "session-index", id+".json"), &project); err != nil {
		return "", "", err
	}
	if !localfile.ValidID(project) {
		return "", "", errors.New("无效的团队项目")
	}
	return filepath.Join(root, "projects", project, "sessions", id), project, nil
}

// ReadArchive reads metadata and complete transcript lines from an older
// installation. The index and session must agree on the owning project.
func ReadArchive(root, id string, offset int64) (Session, []Record, int64, error) {
	if offset < 0 {
		return Session{}, nil, offset, errors.New("无效的团队记录")
	}
	s, base, err := archivedSession(root, id)
	if err != nil {
		return Session{}, nil, offset, err
	}
	rows, next, err := readRecords(base, offset)
	return s, rows, next, err
}

// ArchiveHistory reads the old feed without parsing the entire event stream.
func ArchiveHistory(root, id string) ([]team.FeedItem, error) {
	s, _, err := archivedSession(root, id)
	return s.History, err
}

func archivedSession(root, id string) (Session, string, error) {
	base, project, err := archiveBase(filepath.Join(root, "team"), id)
	if err != nil {
		return Session{}, "", err
	}
	var s Session
	if err = localfile.ReadJSON(base+".json", &s); err != nil {
		return Session{}, "", err
	}
	if s.ID != id || project != "" && project != s.WorkspaceID {
		return Session{}, "", errors.New("团队会话标识不匹配")
	}
	s.Status = "archived"
	return s, base, nil
}

func readRecords(base string, offset int64) ([]Record, int64, error) {
	f, err := os.Open(base + ".jsonl")
	if errors.Is(err, os.ErrNotExist) {
		return nil, offset, nil
	}
	if err != nil {
		return nil, offset, err
	}
	defer f.Close()
	if _, err = f.Seek(offset, io.SeekStart); err != nil {
		return nil, offset, err
	}
	r := bufio.NewReader(f)
	var records []Record
	for {
		line, err := r.ReadBytes('\n')
		if err == io.EOF {
			return records, offset, nil
		}
		if err != nil {
			return nil, offset, err
		}
		var rec Record
		if err = json.Unmarshal(line, &rec); err != nil {
			return nil, offset, fmt.Errorf("团队记录损坏: %w", err)
		}
		records = append(records, rec)
		offset += int64(len(line))
	}
}
