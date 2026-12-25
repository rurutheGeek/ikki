package plugins

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	MaxZip   = 20 << 20 // bytes of an uploaded zip
	maxTotal = 50 << 20 // bytes of a plugin
	maxFiles = 1000
)

// Install unpacks a zip with a plugin, in place of an older version of it.
func (s *Set) Install(r io.ReaderAt, size int64) (*Plugin, error) {
	return s.installZip(r, size, nil, "")
}

// installZip also keeps where the zip is from. With an id it is an update of
// that plugin and must not become another one.
func (s *Set) installZip(r io.ReaderAt, size int64, from *Origin, id string) (*Plugin, error) {
	if s.Dir == "" {
		return nil, errors.New("this server has no folder for plugins")
	}
	z, err := zip.NewReader(r, size)
	if err != nil {
		return nil, errors.New("the file is not a zip")
	}
	folder := ""
	if from != nil {
		if folder = cleanPath(from.Path); commitID.MatchString(z.Comment) { // GitHub writes it there
			from.Commit = z.Comment
		}
	}
	s.install.Lock()
	defer s.install.Unlock()
	if x := s.Get(id); id != "" && x != nil && from.Commit != "" && x.GitHub.Commit == from.Commit {
		return nil, ErrNoChange
	}
	if err := os.MkdirAll(s.Dir, 0o750); err != nil {
		return nil, err
	}
	// unpack beside the plugins first: a bad zip changes nothing
	tmp, err := os.MkdirTemp(s.Dir, ".install-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	fresh, old := filepath.Join(tmp, "new"), filepath.Join(tmp, "old")
	if err := unpack(z, fresh, folder); err != nil {
		return nil, err
	}
	if err := writeOrigin(fresh, from); err != nil {
		return nil, err
	}
	p, err := Read(os.DirFS(fresh))
	if err != nil {
		return nil, err
	}
	if id != "" && p.ID != id {
		return nil, fmt.Errorf("the plugin there now has the id %q", p.ID)
	}
	if x := s.Get(p.ID); x != nil && x.BuiltIn {
		return nil, ErrBuiltIn
	}
	dst := filepath.Join(s.Dir, p.ID)
	if err := os.Rename(dst, old); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err := os.Rename(fresh, dst); err != nil {
		os.Rename(old, dst)
		return nil, err
	}
	s.Stop(p.ID)
	s.Load()
	return p, nil
}

// Remove deletes an installed plugin. What it kept for users stays, for when
// it is installed again.
func (s *Set) Remove(id string) error {
	s.install.Lock()
	defer s.install.Unlock()
	p := s.Get(id)
	if p == nil {
		return ErrNotFound
	}
	if p.BuiltIn {
		return ErrBuiltIn
	}
	if err := os.RemoveAll(filepath.Join(s.Dir, id)); err != nil {
		return err
	}
	s.Stop(id)
	if p.Server && s.Data != nil { // its settings may be keys; it asks again when it comes back
		s.Data.SetSetting(context.Background(), stateKey(id), "")
	}
	s.Load()
	return nil
}

// unpack writes the plugin in a zip to dir. The plugin may be in a folder of
// the zip, as in the ones GitHub makes; folder names one inside of that.
func unpack(z *zip.Reader, dir, folder string) error {
	root, found := "", false
	for _, f := range z.File {
		name := strings.ReplaceAll(f.Name, `\`, "/")
		if path.Base(name) != "plugin.json" {
			continue
		}
		at := strings.TrimSuffix(name, "plugin.json")
		if _, inside, _ := strings.Cut(at, "/"); folder != "" && inside != folder {
			continue
		}
		if !found || len(at) < len(root) {
			root, found = at, true
		}
	}
	if !found {
		return errors.New("there is no plugin.json in the zip")
	}
	files, left := 0, int64(maxTotal)
	for _, f := range z.File {
		name, inside := strings.CutPrefix(strings.ReplaceAll(f.Name, `\`, "/"), root)
		if !inside || name == "" || strings.HasSuffix(name, "/") {
			continue
		}
		if !filepath.IsLocal(filepath.FromSlash(name)) || !f.Mode().IsRegular() {
			return fmt.Errorf("the zip has something that is not a plain file: %s", f.Name)
		}
		if files++; files > maxFiles {
			return fmt.Errorf("the plugin has more than %d files", maxFiles)
		}
		n, err := unpackFile(f, filepath.Join(dir, filepath.FromSlash(name)), min(left, maxFile))
		if err != nil {
			return err
		}
		left -= n
	}
	return nil
}

func unpackFile(f *zip.File, dst string, limit int64) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return 0, err
	}
	in, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, io.LimitReader(in, limit+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > limit {
		err = errors.New("the plugin is too large")
	}
	return n, err
}
