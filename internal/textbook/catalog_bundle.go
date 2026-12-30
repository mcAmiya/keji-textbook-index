package textbook

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

const (
	// CatalogBundleSchemaVersion identifies the signed wire format consumed by
	// 课藏. Bump it if any signed field or canonicalization rule changes.
	CatalogBundleSchemaVersion = 1
	// DefaultCatalogSigningKeyID must match a public key trusted by 课藏.
	DefaultCatalogSigningKeyID = "kecang-catalog-v1"
)

const catalogBundleDomain = "kecang-catalog-bundle:v1"

// CatalogBundle is the signed hand-off from 课迹 to 课藏. The catalogue bytes
// are base64 encoded so JSON whitespace never changes their SHA-256. The
// signature covers every field except signature itself.
type CatalogBundle struct {
	SchemaVersion      int    `json:"schema_version"`
	KeyID              string `json:"key_id"`
	PublishedAt        string `json:"published_at"`
	CatalogGeneratedAt string `json:"catalog_generated_at"`
	CatalogSHA256      string `json:"catalog_sha256"`
	CatalogSize        int    `json:"catalog_size"`
	CatalogBase64      string `json:"catalog_base64"`
	Signature          string `json:"signature"`
}

func catalogBundleSigningMessage(keyID, publishedAt, catalogGeneratedAt, catalogSHA256 string, catalogSize int) []byte {
	return []byte(fmt.Sprintf("%s\n%s\n%s\n%s\n%s\n%d",
		catalogBundleDomain, keyID, publishedAt, catalogGeneratedAt, catalogSHA256, catalogSize))
}

// DecodeCatalogSigningSeed reads a base64-encoded 32-byte Ed25519 seed.
func DecodeCatalogSigningSeed(encoded []byte) ([]byte, error) {
	text := strings.TrimSpace(string(encoded))
	if text == "" {
		return nil, errors.New("catalog signing key is empty")
	}
	for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding} {
		seed, err := encoding.DecodeString(text)
		if err == nil && len(seed) == ed25519.SeedSize {
			return seed, nil
		}
	}
	return nil, errors.New("catalog signing key must be a base64-encoded 32-byte Ed25519 seed")
}

// SignCatalogBundle signs the exact compact catalogue bytes written to
// data/catalog.bundle.json. publishedAt is assigned by the publisher clock.
func SignCatalogBundle(catalogJSON []byte, catalogGeneratedAt string, publishedAt time.Time, keyID string, seed []byte) ([]byte, error) {
	if len(seed) != ed25519.SeedSize {
		return nil, errors.New("invalid Ed25519 signing seed length")
	}
	keyID = strings.TrimSpace(keyID)
	if keyID == "" {
		return nil, errors.New("catalog signing key id is empty")
	}
	if _, err := time.Parse(time.RFC3339Nano, catalogGeneratedAt); err != nil {
		return nil, fmt.Errorf("invalid catalog generated_at: %w", err)
	}
	sum := sha256.Sum256(catalogJSON)
	digest := hex.EncodeToString(sum[:])
	published := publishedAt.UTC().Format(time.RFC3339Nano)
	message := catalogBundleSigningMessage(keyID, published, catalogGeneratedAt, digest, len(catalogJSON))
	signature := ed25519.Sign(ed25519.NewKeyFromSeed(seed), message)
	bundle := CatalogBundle{
		SchemaVersion:      CatalogBundleSchemaVersion,
		KeyID:              keyID,
		PublishedAt:        published,
		CatalogGeneratedAt: catalogGeneratedAt,
		CatalogSHA256:      digest,
		CatalogSize:        len(catalogJSON),
		CatalogBase64:      base64.StdEncoding.EncodeToString(catalogJSON),
		Signature:          base64.StdEncoding.EncodeToString(signature),
	}
	data, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode catalog bundle: %w", err)
	}
	return append(data, '\n'), nil
}

// ReadCatalogSigningKey loads the private seed without ever printing it.
func ReadCatalogSigningKey(path string) ([]byte, error) {
	encoded, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read catalog signing key: %w", err)
	}
	return DecodeCatalogSigningSeed(encoded)
}
