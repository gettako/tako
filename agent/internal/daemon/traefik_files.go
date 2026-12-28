package daemon

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// TraefikFilesActionPrefix identifies a ContainerAction payload that lists, reads, writes or deletes
// this node's Traefik files.
const TraefikFilesActionPrefix = "traefik-files:"

type traefikFilesRequest struct {
	Op      string `json:"op"` // list, read, write or delete
	Name    string `json:"name"`
	Content string `json:"content"`
}

type traefikFile struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	UpdatedAt string `json:"updatedAt"`
	Content   string `json:"content,omitempty"` // not in a list
}

// traefikFilesResponse holds the files asked for. Missing means the named file does not exist.
type traefikFilesResponse struct {
	Files   []traefikFile `json:"files"`
	Missing bool          `json:"missing,omitempty"`
}

var traefikFileName = regexp.MustCompile(`(?i)^[a-z0-9_-]+(\.[a-z0-9_-]+)*\.ya?ml$`)

func (d *Daemon) runTraefikFiles(ctx context.Context, payload string) (ok bool, msg string) {
	var req traefikFilesRequest
	if err := json.Unmarshal([]byte(payload), &req); err != nil {
		return false, "invalid traefik-files payload"
	}
	res := traefikFilesResponse{Files: []traefikFile{}}
	files, err := d.traefikFiles(ctx, traefikDynamicDir(), req)
	switch {
	case errors.Is(err, os.ErrNotExist):
		res.Missing = true
	case err != nil:
		return false, err.Error()
	default:
		res.Files = append(res.Files, files...)
	}
	out, err := json.Marshal(res)
	if err != nil {
		return false, err.Error()
	}
	return true, string(out)
}

func (d *Daemon) traefikFiles(ctx context.Context, dir string, req traefikFilesRequest) ([]traefikFile, error) {
	if req.Op == "list" {
		return d.listTraefikFiles(ctx, dir)
	}
	if !traefikFileName.MatchString(req.Name) || len(req.Name) > 64 {
		return nil, fmt.Errorf("invalid Traefik file name %q", req.Name)
	}
	if req.Name == "traefik.yml" {
		switch req.Op {
		case "read":
		case "write":
			if d.dockerCli == nil {
				return nil, errors.New("docker is not available on this node")
			}
			if err := d.dockerCli.WriteTraefikStatic(ctx, []byte(req.Content)); err != nil {
				return nil, err
			}
		default:
			return nil, errors.New("traefik.yml cannot be deleted")
		}
		f, err := d.staticTraefikFile(ctx)
		return []traefikFile{f}, err
	}

	path := filepath.Join(dir, req.Name)
	switch req.Op {
	case "read":
		f, err := readTraefikFile(path)
		return []traefikFile{f}, err
	case "delete":
		return nil, os.Remove(path)
	case "write":
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		// Replace in one step, so Traefik never reads half a file.
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, []byte(req.Content), 0o644); err != nil {
			return nil, err
		}
		if err := os.Rename(tmp, path); err != nil {
			return nil, err
		}
		f, err := readTraefikFile(path)
		return []traefikFile{f}, err
	}
	return nil, fmt.Errorf("unknown traefik-files operation %q", req.Op)
}

func (d *Daemon) listTraefikFiles(ctx context.Context, dir string) ([]traefikFile, error) {
	var files []traefikFile
	if f, err := d.staticTraefikFile(ctx); err != nil {
		log.Printf("[tako-agent] traefik.yml is left out of the file list: %v", err)
	} else {
		f.Content = ""
		files = append(files, f)
	}
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !traefikFileName.MatchString(entry.Name()) || entry.Name() == "traefik.yml" {
			continue
		}
		fi, err := entry.Info()
		if os.IsNotExist(err) {
			continue // removed since the directory was read
		}
		if err != nil {
			return nil, err
		}
		files = append(files, describeTraefikFile(fi, nil))
	}
	return files, nil
}

func readTraefikFile(path string) (traefikFile, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return traefikFile{}, err
	}
	if !fi.Mode().IsRegular() { // a link could lead out of the directory
		return traefikFile{}, os.ErrNotExist
	}
	content, err := os.ReadFile(path)
	return describeTraefikFile(fi, content), err
}

func describeTraefikFile(fi os.FileInfo, content []byte) traefikFile {
	return traefikFile{Name: fi.Name(), Size: fi.Size(), UpdatedAt: fi.ModTime().UTC().Format(time.RFC3339), Content: string(content)}
}

// staticTraefikFile reads Traefik's start-up configuration from the Traefik container: the agent
// only has a mount of the dynamic directory. It is written through a helper (WriteTraefikStatic).
func (d *Daemon) staticTraefikFile(ctx context.Context) (traefikFile, error) {
	if d.dockerCli == nil {
		return traefikFile{}, errors.New("docker is not available on this node")
	}
	rc, _, err := d.dockerCli.RawClient().CopyFromContainer(ctx, "tako-traefik", "/etc/traefik/traefik.yml")
	if err != nil {
		return traefikFile{}, fmt.Errorf("could not read traefik.yml: %w", err)
	}
	defer rc.Close()
	tr := tar.NewReader(rc)
	hdr, err := tr.Next()
	if err != nil {
		return traefikFile{}, fmt.Errorf("could not read traefik.yml: %w", err)
	}
	content, err := io.ReadAll(tr)
	if err != nil {
		return traefikFile{}, fmt.Errorf("could not read traefik.yml: %w", err)
	}
	return describeTraefikFile(hdr.FileInfo(), content), nil
}
