package agentrun

import (
	"bufio"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/klauspost/compress/zstd"
)

// DshTurn holds only the data missing from earlier Web and ACP adapters.
type DshTurn struct {
	Start, End time.Time
	Usage      Usage
	Events     []Event
}

// ReadDshHistory reads the local log without taking ownership of a session.
// Workspace directory names are encoded by Dsh and may change across versions.
func ReadDshHistory(id string) []DshTurn {
	if _, err := uuid.Parse(id); err != nil || len(id) != 36 {
		return nil
	}
	home := usageHome(os.Environ())
	dir := expandUsagePath(os.Getenv("DSH_HOME"), home)
	if dir == "" {
		dir = filepath.Join(home, ".dsh")
	}
	root, err := os.OpenRoot(filepath.Join(dir, "sessions"))
	if err != nil {
		return nil
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		f, err := root.Open(filepath.Join(entry.Name(), id, "session.v4.jsonl.zstd"))
		if err != nil {
			continue
		}
		defer f.Close()
		dec, err := zstd.NewReader(f, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(64<<20))
		if err != nil {
			return nil
		}
		defer dec.Close()
		return readDshTurns(io.LimitReader(dec, 128<<20), id)
	}
	return nil
}

func readDshTurns(r io.Reader, id string) []DshTurn {
	scan := bufio.NewScanner(r)
	scan.Buffer(make([]byte, 64<<10), 16<<20)
	var turns []DshTurn
	var turn DshTurn
	var header struct{ Type, ID string }
	if !scan.Scan() || json.Unmarshal(scan.Bytes(), &header) != nil || header.Type != "session" || header.ID != id {
		return nil
	}
	for scan.Scan() {
		var record struct {
			Type string
			Time int64
			Data json.RawMessage
		}
		if json.Unmarshal(scan.Bytes(), &record) != nil {
			break
		}
		at := time.UnixMilli(record.Time)
		switch record.Type {
		case "turn/start":
			turn = DshTurn{Start: at}
		case "assistant/message", "tool/result":
			if turn.Start.IsZero() {
				continue
			}
			var data dshEventData
			if json.Unmarshal(record.Data, &data) != nil {
				return turns
			}
			if record.Type == "assistant/message" {
				data.addUsage(&turn.Usage)
				if thought := data.content("reasoning"); thought != "" {
					turn.Events = append(turn.Events, Event{Kind: KindReasoning, Text: thought, At: at})
				}
			} else if change, ok := data.fileEvent(); ok {
				change.At = at
				turn.Events = append(turn.Events, change)
			}
		case "turn/end":
			if !turn.Start.IsZero() {
				turn.End = at
				turns = append(turns, turn)
				turn = DshTurn{}
			}
		}
	}
	return turns
}
