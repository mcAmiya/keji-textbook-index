package textbook

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSignCatalogBundleVerifiesExactPublishedBytes(t *testing.T) {
	seed := bytes.Repeat([]byte{0x5a}, ed25519.SeedSize)
	public := ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey)
	catalog := []byte("{\n  \"books\": [],\n  \"note\": \"空白也是被签名的原文件\"\n}\n")
	generatedAt := "2026-12-30T15:00:00Z"
	publishedAt := time.Date(2026, 12, 30, 15, 0, 2, 123456789, time.UTC)
	raw, err := SignCatalogBundle(catalog, generatedAt, publishedAt, DefaultCatalogSigningKeyID, seed)
	if err != nil {
		t.Fatal(err)
	}
	var bundle CatalogBundle
	if err := json.Unmarshal(raw, &bundle); err != nil {
		t.Fatal(err)
	}
	decoded, err := base64.StdEncoding.DecodeString(bundle.CatalogBase64)
	if err != nil || !bytes.Equal(decoded, catalog) {
		t.Fatalf("decoded catalogue differs: %v", err)
	}
	sum := sha256.Sum256(decoded)
	if bundle.SchemaVersion != CatalogBundleSchemaVersion || bundle.KeyID != DefaultCatalogSigningKeyID ||
		bundle.CatalogGeneratedAt != generatedAt || bundle.PublishedAt != publishedAt.Format(time.RFC3339Nano) ||
		bundle.CatalogSize != len(catalog) || bundle.CatalogSHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("bundle metadata mismatch: %+v", bundle)
	}
	signature, err := base64.StdEncoding.DecodeString(bundle.Signature)
	if err != nil {
		t.Fatal(err)
	}
	message := catalogBundleSigningMessage(bundle.KeyID, bundle.PublishedAt, bundle.CatalogGeneratedAt, bundle.CatalogSHA256, bundle.CatalogSize)
	if !ed25519.Verify(public, message, signature) {
		t.Fatal("valid bundle signature did not verify")
	}
	// Any whitespace or metadata change invalidates the signature. Changing the
	// payload requires forging the signed digest and size as well.
	changedCatalog := append(append([]byte{}, catalog...), '\n')
	changedSum := sha256.Sum256(changedCatalog)
	for name, mutated := range map[string]CatalogBundle{
		"catalog whitespace": func() CatalogBundle {
			b := bundle
			b.CatalogBase64 = base64.StdEncoding.EncodeToString(changedCatalog)
			b.CatalogSHA256 = hex.EncodeToString(changedSum[:])
			b.CatalogSize = len(changedCatalog)
			return b
		}(),
		"published at": func() CatalogBundle { b := bundle; b.PublishedAt = "2026-12-30T15:00:03Z"; return b }(),
		"key id":       func() CatalogBundle { b := bundle; b.KeyID = "another-key"; return b }(),
	} {
		t.Run(name, func(t *testing.T) {
			sig, _ := base64.StdEncoding.DecodeString(mutated.Signature)
			msg := catalogBundleSigningMessage(mutated.KeyID, mutated.PublishedAt, mutated.CatalogGeneratedAt, mutated.CatalogSHA256, mutated.CatalogSize)
			if ed25519.Verify(public, msg, sig) {
				t.Fatal("mutated bundle unexpectedly verified")
			}
		})
	}
}

func TestSignCatalogBundleRejectsInvalidInputs(t *testing.T) {
	clock := time.Date(2026, 12, 30, 15, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		seed []byte
		key  string
		at   string
	}{
		"short seed":   {[]byte{1, 2, 3}, "id", "2026-12-30T15:00:00Z"},
		"empty key id": {bytes.Repeat([]byte{1}, 32), " ", "2026-12-30T15:00:00Z"},
		"bad time":     {bytes.Repeat([]byte{1}, 32), "id", "yesterday"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := SignCatalogBundle([]byte("{}"), tc.at, clock, tc.key, tc.seed); err == nil {
				t.Fatal("expected signing failure")
			}
		})
	}
	if _, err := DecodeCatalogSigningSeed([]byte("not-base64")); err == nil {
		t.Fatal("invalid seed decoded")
	}
	valid := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{3}, ed25519.SeedSize))
	if seed, err := DecodeCatalogSigningSeed([]byte(" " + valid + "\n")); err != nil || len(seed) != ed25519.SeedSize {
		t.Fatalf("valid seed was rejected: %v", err)
	}
}

func TestBuildSignedSitePublishesVerifiableBundleOnlyWhenSigned(t *testing.T) {
	f := newFixtureServer(t)
	r := f.newRun(t)
	r.opts.SiteDir = ""
	report, err := Run(context.Background(), r.opts)
	if err != nil || !report.Success {
		t.Fatalf("metadata sync failed: %+v, %v", report, err)
	}
	templateDir := filepath.Join(r.dir, "template")
	if err := os.MkdirAll(filepath.Join(templateDir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(templateDir, "index.html"), []byte("<h1>课迹</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	seed := bytes.Repeat([]byte{0x33}, ed25519.SeedSize)
	public := ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey)
	published := time.Date(2026, 12, 30, 16, 0, 0, 0, time.UTC)
	outDir := filepath.Join(r.dir, "signed")
	signer := SiteSigner{KeyID: DefaultCatalogSigningKeyID, Seed: seed, Now: func() time.Time { return published }}
	if err := BuildSignedSite(r.opts.StatePath, r.opts.ChangesPath, templateDir, outDir, signer); err != nil {
		t.Fatal(err)
	}
	catalogBytes, err := os.ReadFile(filepath.Join(outDir, "data", "catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(outDir, "data", "catalog.bundle.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), base64.StdEncoding.EncodeToString(seed)) {
		t.Fatal("signed output leaked the private seed")
	}
	if _, err := os.Stat(filepath.Join(outDir, "catalog-signing.key")); !os.IsNotExist(err) {
		t.Fatalf("output unexpectedly contains private key material: %v", err)
	}
	var bundle CatalogBundle
	if err := json.Unmarshal(raw, &bundle); err != nil {
		t.Fatal(err)
	}
	decoded, err := base64.StdEncoding.DecodeString(bundle.CatalogBase64)
	if err != nil || !bytes.Equal(decoded, catalogBytes) {
		t.Fatalf("signed bundle does not embed the published catalogue bytes: %v", err)
	}
	if bundle.PublishedAt != published.Format(time.RFC3339Nano) {
		t.Fatalf("published_at = %q", bundle.PublishedAt)
	}
	signature, err := base64.StdEncoding.DecodeString(bundle.Signature)
	if err != nil {
		t.Fatal(err)
	}
	message := catalogBundleSigningMessage(bundle.KeyID, bundle.PublishedAt, bundle.CatalogGeneratedAt, bundle.CatalogSHA256, bundle.CatalogSize)
	if !ed25519.Verify(public, message, signature) {
		t.Fatal("published bundle signature did not verify")
	}
	unsignedDir := filepath.Join(r.dir, "unsigned")
	if err := BuildSite(r.opts.StatePath, r.opts.ChangesPath, templateDir, unsignedDir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(unsignedDir, "data", "catalog.bundle.json")); !os.IsNotExist(err) {
		t.Fatalf("unsigned build unexpectedly published a signed bundle: %v", err)
	}
	if err := BuildSignedSite(r.opts.StatePath, r.opts.ChangesPath, templateDir, filepath.Join(r.dir, "bad"), SiteSigner{Seed: []byte("short")}); err == nil {
		t.Fatal("signed build accepted an invalid seed")
	}
}
