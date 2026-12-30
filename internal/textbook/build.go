package textbook

import (
	"crypto/ed25519"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// SiteSigner turns the compiled catalogue into a signed bundle consumed by
// 课藏. The private seed never belongs in the repository or Pages output.
type SiteSigner struct {
	KeyID string
	Seed  []byte
	Now   func() time.Time
}

// BuildSite renders the compiled public site into outDir. The metadata source
// is the committed state, so building never contacts the official platform.
// Static UI templates are copied from templateDir; generated data and llms.txt
// overwrite any stale copies in the output.
func BuildSite(statePath, changesPath, templateDir, outDir string) error {
	return buildSite(statePath, changesPath, templateDir, outDir, nil)
}

// BuildSignedSite builds the ordinary static site and additionally publishes
// data/catalog.bundle.json signed with signer. The bundle contains the exact
// data/catalog.json bytes published on GitHub Pages.
func BuildSignedSite(statePath, changesPath, templateDir, outDir string, signer SiteSigner) error {
	if len(signer.Seed) != ed25519.SeedSize {
		return fmt.Errorf("signed build requires a 32-byte Ed25519 signing seed")
	}
	if signer.KeyID == "" {
		signer.KeyID = DefaultCatalogSigningKeyID
	}
	if signer.Now == nil {
		signer.Now = time.Now
	}
	return buildSite(statePath, changesPath, templateDir, outDir, &signer)
}

func buildSite(statePath, changesPath, templateDir, outDir string, signer *SiteSigner) error {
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
	if err := generateSite(state, changes, outDir); err != nil {
		return err
	}
	if signer == nil {
		return nil
	}
	catalogJSON, err := os.ReadFile(filepath.Join(outDir, "data", "catalog.json"))
	if err != nil {
		return fmt.Errorf("read published catalogue for signing: %w", err)
	}
	site := publicSite(state)
	signed, err := SignCatalogBundle(catalogJSON, site.GeneratedAt, signer.Now(), signer.KeyID, signer.Seed)
	if err != nil {
		return fmt.Errorf("sign catalogue bundle: %w", err)
	}
	if err := writeFileAtomic(filepath.Join(outDir, "data", "catalog.bundle.json"), signed, 0o644); err != nil {
		return fmt.Errorf("write signed catalogue bundle: %w", err)
	}
	return nil
}
