//go:build unix

package keeldesktop

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	localstore "github.com/openmodu/onecatch/internal/repo/localstore"
)

type singleInstance struct {
	lockFile     *os.File
	listener     net.Listener
	sockPath     string
	mu           sync.Mutex
	closed       bool
	handler      func(token string)
	pending      bool
	pendingToken string
}

type singleInstanceRequest struct {
	Action string `json:"action"`
	Token  string `json:"token,omitempty"`
}

func activationTokenFromEnv() string {
	for _, key := range []string{"XDG_ACTIVATION_TOKEN", "DESKTOP_STARTUP_ID"} {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			return value
		}
	}
	return ""
}

func singleInstanceSocketPath(paths localstore.Paths) string {
	candidate := filepath.Join(paths.Locks, "desktop.sock")
	// Unix domain socket paths are capped at 104-108 bytes across Darwin/Linux.
	if len(candidate) < 96 {
		return candidate
	}
	sum := sha256.Sum256([]byte(paths.Root))
	return filepath.Join(os.TempDir(), "onecatch-"+hex.EncodeToString(sum[:8])+".sock")
}

// acquireSingleInstance ensures only one resident desktop process owns a given
// data directory. A second launch hands off a show request (with any desktop
// activation token) to the running instance and exits without creating a
// duplicate tray icon.
func acquireSingleInstance(dataRoot string) (*singleInstance, bool, error) {
	paths, err := localstore.ResolvePaths(dataRoot)
	if err != nil {
		return nil, false, err
	}
	if err := os.MkdirAll(paths.Locks, 0o700); err != nil {
		return nil, false, err
	}
	lockPath := filepath.Join(paths.Locks, "desktop.lock")
	sockPath := singleInstanceSocketPath(paths)

	// Retry once if the previous process is in the middle of exiting (e.g.
	// during an auto-update relaunch).
	for attempt := 0; attempt < 2; attempt++ {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			return nil, false, err
		}
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			_ = os.Remove(sockPath)
			ln, lerr := net.Listen("unix", sockPath)
			if lerr != nil {
				_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
				_ = f.Close()
				return nil, false, lerr
			}
			_ = os.Chmod(sockPath, 0o600)
			inst := &singleInstance{lockFile: f, listener: ln, sockPath: sockPath}
			go inst.serve(ln)
			return inst, false, nil
		}
		_ = f.Close()
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) {
			return nil, false, err
		}
		if notifyRunningInstance(sockPath, activationTokenFromEnv()) == nil {
			return nil, true, nil
		}
		if attempt == 0 {
			time.Sleep(200 * time.Millisecond)
		}
	}
	// Another instance still holds desktop.lock even if its wakeup socket is
	// not reachable yet; refuse to launch a duplicate tray process.
	return nil, true, nil
}

func notifyRunningInstance(sockPath, token string) error {
	payload, err := json.Marshal(singleInstanceRequest{Action: "show", Token: token})
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	var lastErr error
	for attempt := 0; attempt < 8; attempt++ {
		conn, err := net.DialTimeout("unix", sockPath, 300*time.Millisecond)
		if err != nil {
			lastErr = err
			time.Sleep(50 * time.Millisecond)
			continue
		}
		_ = conn.SetDeadline(time.Now().Add(time.Second))
		_, werr := conn.Write(payload)
		if werr == nil {
			_, _ = bufio.NewReader(conn).ReadString('\n')
		}
		_ = conn.Close()
		if werr == nil {
			return nil
		}
		lastErr = werr
	}
	return lastErr
}

func (s *singleInstance) setHandler(fn func(token string)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.handler = fn
	pending, token := s.pending, s.pendingToken
	s.pending, s.pendingToken = false, ""
	s.mu.Unlock()
	if pending && fn != nil {
		fn(token)
	}
}

func (s *singleInstance) serve(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		s.handleConn(conn)
	}
}

func (s *singleInstance) handleConn(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(time.Second))
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil && len(line) == 0 {
		return
	}
	var req singleInstanceRequest
	if json.Unmarshal([]byte(strings.TrimSpace(line)), &req) != nil {
		return
	}
	_, _ = conn.Write([]byte("ok\n"))
	if req.Action != "show" {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	fn := s.handler
	if fn == nil {
		s.pending = true
		s.pendingToken = req.Token
	}
	s.mu.Unlock()
	if fn != nil {
		fn(req.Token)
	}
}

func (s *singleInstance) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	ln, sockPath, f := s.listener, s.sockPath, s.lockFile
	s.listener, s.lockFile, s.handler = nil, nil, nil
	s.mu.Unlock()
	if ln != nil {
		_ = ln.Close()
	}
	if sockPath != "" {
		_ = os.Remove(sockPath)
	}
	if f != nil {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		return f.Close()
	}
	return nil
}
