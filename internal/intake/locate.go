package intake

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

// LocationReceipt contains only selected paths and file metadata. The
// private portfolio goes to a separate file, never to the terminal.
type LocationReceipt struct {
	Base      string     `json:"base"`
	Under     string     `json:"under"`
	Input     string     `json:"inputSHA256"`
	SHA256    string     `json:"portfolioSHA256"`
	Inspected int        `json:"inspected"`
	Skipped   int        `json:"skipped"`
	Matches   []Location `json:"matches"`
}

type Location struct {
	Area    int    `json:"area"`
	Helper  int    `json:"helper,omitempty"`
	Located string `json:"located"`
	File
}

var (
	errScope     = errors.New("select one eligible repository subdirectory and a full lowercase commit ID")
	errDiscovery = errors.New("choose a smaller directory with 1 to 256 readable JavaScript candidates")
	// Only the first declaration, directly after whitespace, is discoverable.
	// The protected guest remains responsible for parsing the entire file.
	firstFunction = regexp.MustCompile(`^(export[ \t]+)?function[ \t]+([a-zA-Z_$][0-9a-zA-Z_$]{0,63})[ \t]*\(`)
)

func directoryPaths(raw []byte, under string) ([]string, int, error) {
	var paths []string
	skipped := 0
	for len(raw) > 0 {
		record, rest, found := bytes.Cut(raw, []byte{0})
		header, name, ok := strings.Cut(string(record), "\t")
		fields := strings.Fields(header)
		if !found || !ok || !strings.HasPrefix(name, under+"/") || len(fields) != 4 || !objectID.MatchString(fields[2]) {
			return nil, 0, errGit
		}
		raw = rest
		if fields[0] != "100644" || fields[1] != "blob" || !project.Modifiable(name) || !strings.HasSuffix(name, ".js") {
			skipped++
			continue
		}
		size, err := strconv.Atoi(fields[3])
		if err != nil || size < 0 {
			return nil, 0, errGit
		}
		if size == 0 || size > 3200 {
			skipped++
			continue
		}
		paths = append(paths, name)
		if len(paths) > 256 {
			return nil, 0, errDiscovery
		}
	}
	if len(paths) == 0 {
		return nil, 0, errDiscovery
	}
	return paths, skipped, nil
}

// LocatePortfolio fills missing file paths (or names for explicit paths)
// inside the authorized directory. It never interprets repository code,
// runs a baseline or gives a worker access to a directory.
func LocatePortfolio(ctx context.Context, dir, commit, under string, raw []byte) (LocationReceipt, []byte, error) {
	var empty, receipt LocationReceipt
	if !objectID.MatchString(commit) || !project.Modifiable(under) || strings.HasPrefix(under, "-") {
		return empty, nil, errScope
	}
	var p Portfolio
	if strictjson.Decode(bytes.NewReader(raw), &p, 4<<20) != nil || len(p.Areas) < 2 || len(p.Areas) > 12 {
		return empty, nil, errors.New("provide a portfolio with 2 to 12 product areas")
	}
	for _, a := range p.Areas {
		if len(a.Checks.Helpers) > 3 {
			return empty, nil, errors.New("use at most three helper files per area")
		}
		for _, path := range a.paths() {
			if path != "" && (!strings.HasPrefix(path, under+"/") || !project.Modifiable(path) || !strings.HasSuffix(path, ".js")) {
				return empty, nil, errScope
			}
		}
	}
	receipt = LocationReceipt{Base: commit, Under: under, Input: digest(raw)}
	_, files, err := loadCommit(ctx, dir, commit, func(ctx context.Context, r reader, base string) (map[string]string, error) {
		tree, err := r.run(ctx, r.tmp, nil, 512<<10, "ls-tree", "-r", "-l", "-z", "--full-tree", base, "--", under+"/")
		if err != nil {
			return nil, err
		}
		paths, skipped, err := directoryPaths(tree, under)
		if err != nil {
			return nil, err
		}
		receipt.Inspected, receipt.Skipped = len(paths), skipped
		return r.selected(ctx, base, paths)
	})
	if err != nil {
		return empty, nil, err
	}
	if err = receipt.match(&p, files); err != nil {
		return empty, nil, err
	}
	paths, err := p.files()
	if err != nil {
		return empty, nil, err
	}
	selected := make(map[string]string, len(paths))
	for _, path := range paths {
		selected[path] = files[path]
	}
	if _, _, err = p.validate(commit, selected); err != nil {
		return empty, nil, fmt.Errorf("invalid resolved portfolio: %w", err)
	}
	data, err := json.Marshal(p)
	if err != nil || len(data) >= 4<<20 {
		return empty, nil, errors.New("resolved portfolio exceeds intake size")
	}
	data = append(data, '\n')
	receipt.SHA256 = digest(data)
	return receipt, data, nil
}

func (r *LocationReceipt) match(p *Portfolio, files map[string]string) error {
	names := map[string]string{}
	paths := map[string][]string{}
	for path, body := range files {
		if strings.Count(body, "\n") > 100 {
			continue
		}
		header := firstFunction.FindStringSubmatch(strings.TrimLeft(body, " \t\r\n"))
		if len(header) == 0 {
			continue
		}
		names[path] = header[2]
		paths[header[2]] = append(paths[header[2]], path)
	}
	choose := func(area, helper int, path, name *string) error {
		slot := fmt.Sprintf("area %d entry", area)
		if helper != 0 {
			slot = fmt.Sprintf("area %d helper %d", area, helper)
		}
		located := "confirmed"
		switch {
		case *path == "" && *name == "":
			return fmt.Errorf("%s needs a function or path", slot)
		case *path == "":
			candidates := paths[*name]
			if len(candidates) > 1 {
				return fmt.Errorf("%s matches multiple files, supply its exact path", slot)
			}
			if len(candidates) == 0 {
				return fmt.Errorf("%s has no matching first declaration", slot)
			}
			*path = candidates[0]
			located = "path"
		case *name == "":
			*name = names[*path]
			located = "function"
		}
		if *name == "" || names[*path] != *name {
			return fmt.Errorf("%s does not match the first declaration in an eligible file", slot)
		}
		content := files[*path]
		r.Matches = append(r.Matches, Location{area, helper, located, File{Path: *path, Bytes: len(content), SHA256: digest([]byte(content))}})
		return nil
	}
	for i := range p.Areas {
		c := &p.Areas[i].Checks
		if err := choose(i+1, 0, &c.Path, &c.Function); err != nil {
			return err
		}
		for k := range c.Helpers {
			h := &c.Helpers[k]
			if err := choose(i+1, k+1, &h.Path, &h.Function); err != nil {
				return err
			}
		}
	}
	return nil
}
