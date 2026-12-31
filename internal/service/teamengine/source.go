package teamengine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/openmodu/onecatch/pkg/localfile"
)

// Track the upstream repository by its stable GitHub ID. Only the pinned
// commit is exported, including when setup uses a local checkout.
const repositoryID = 1442620147
const releaseSource = "https://github.com/huacnlee/"

var packageName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

func repositoryURL(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("https://api.github.com/repositories/%d", repositoryID), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "OneCatch")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("无法查询团队服务的源码仓库 %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("无法查询团队服务的源码仓库，GitHub HTTP %d。也可以用 --source 指定本地仓库", res.StatusCode)
	}
	return parseRepository(io.LimitReader(res.Body, 1<<20))
}

func parseRepository(r io.Reader) (string, error) {
	var repo struct {
		ID   int64
		Name string
		URL  string `json:"html_url"`
	}
	if err := json.NewDecoder(r).Decode(&repo); err != nil || repo.ID != repositoryID || !packageName.MatchString(repo.Name) || repo.URL != releaseSource+repo.Name {
		return "", errors.New("团队服务的源码仓库信息不匹配")
	}
	return repo.URL, nil
}

func readPackageName(code string) (string, error) {
	var pkg struct {
		Name string
		Bin  map[string]string
	}
	if err := localfile.ReadJSON(filepath.Join(code, "package.json"), &pkg); err != nil || !packageName.MatchString(pkg.Name) || pkg.Bin[pkg.Name] != "backend/src/cli.ts" || pkg.Bin["hub"] != pkg.Bin[pkg.Name] {
		return "", errors.New("团队服务的运行时清单不完整，请检查安装目录")
	}
	return pkg.Name, nil
}

func New(root string) Engine {
	dir := filepath.Join(root, "team")
	current := Engine{Home: filepath.Join(dir, "engine")}
	if _, err := os.Lstat(current.Home); !os.IsNotExist(err) {
		return current
	}
	// Previous installs used <package>-engine. Reuse their home in place so
	// credentials, history, stop state and process locks stay together.
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		name, ok := strings.CutSuffix(entry.Name(), "-engine")
		if !ok || !entry.IsDir() || !packageName.MatchString(name) {
			continue
		}
		legacy := Engine{Home: filepath.Join(dir, entry.Name())}
		if pkg, err := readPackageName(legacy.code()); err == nil && name == pkg {
			return legacy
		}
	}
	return current
}

// Use the runtime's supported hub CLI alias in the initial team policies.
// Only bootstrap copies are adapted. Never rewrite the pinned sources,
// their license, or existing user policies and workspaces.
func (e Engine) bootstrapTemplates(target string) error {
	name, err := readPackageName(e.code())
	if err != nil {
		return err
	}
	if err = os.CopyFS(target, os.DirFS(filepath.Join(e.code(), "backend", "templates"))); err != nil {
		return err
	}
	labels := strings.NewReplacer("~/."+name+"/", "~/.onecatch/team/engine/", strings.ToUpper(name[:1])+name[1:], "Team Hub", name, "hub")
	return filepath.WalkDir(target, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() || (filepath.Ext(path) != ".toml" && filepath.Ext(path) != ".md") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if after := labels.Replace(string(b)); after != string(b) {
			return localfile.WriteTextAtomic(path, after)
		}
		return nil
	})
}
