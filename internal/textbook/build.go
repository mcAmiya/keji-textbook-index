package textbook

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// BuildSite renders the compiled public site into outDir. The metadata source
// is the committed state, so building never contacts the official platform.
// Static UI templates are copied from templateDir; generated data and llms.txt
// overwrite any stale copies in the output.
func BuildSite(statePath, changesPath, templateDir, outDir string) error {
	if templateDir == "" {
		templateDir = "site"
	}
	if outDir == "" {
		outDir = "dist"
	}
	state, err := loadState(statePath)
	if err != nil {
		return err
	}
	changes, err := loadChangeLog(changesPath)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(templateDir, "index.html")); err != nil {
		return fmt.Errorf("静态站点模板缺少 index.html: %w", err)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return fmt.Errorf("create site output directory: %w", err)
	}
	err = filepath.WalkDir(templateDir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(templateDir, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		// A gh-pages worktree has a .git file pointing back to the main
		// repository. It is repository metadata, not part of the website.
		if rel == ".git" {
			return nil
		}
		// Data and the AI manifest are generated from state below, never copied
		// from a possibly stale working tree.
		if rel == "data" || rel == "llms.txt" {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		destination := filepath.Join(outDir, rel)
		if entry.IsDir() {
			return os.MkdirAll(destination, 0o755)
		}
		source, err := os.Open(path)
		if err != nil {
			return err
		}
		defer source.Close()
		info, err := entry.Info()
		if err != nil {
			return err
		}
		target, err := os.OpenFile(destination, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode().Perm())
		if err != nil {
			return err
		}
		if _, err := io.Copy(target, source); err != nil {
			_ = target.Close()
			return err
		}
		return target.Close()
	})
	if err != nil {
		return fmt.Errorf("copy static site templates: %w", err)
	}
	return generateSite(state, changes, outDir)
}
