package textbook

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// officialWebConfig is the subset of the official public web_config.json that
// controls asset routing. The public catalogue must never ingest host_private:
// it has no official login session and only uses the public nodes.
type officialWebConfig struct {
	UserLocation string `json:"user_location"`
	HostPublic   string `json:"host_public"`
}

func fetchPublicAssetHosts(ctx context.Context, client *Client, rawURL string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	data, err := client.getBytes(ctx, rawURL, 1<<20)
	if err != nil {
		return nil, fmt.Errorf("fetch official web config: %w", err)
	}
	hosts, err := parsePublicAssetHosts(data)
	if err != nil {
		return nil, fmt.Errorf("parse official web config: %w", err)
	}
	return hosts, nil
}

func parsePublicAssetHosts(data []byte) ([]string, error) {
	var cfg officialWebConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	hosts := normalizePublicAssetHosts([]string{cfg.HostPublic})
	if len(hosts) == 0 {
		return nil, fmt.Errorf("host_public contains no official public CDN origins")
	}
	return hosts, nil
}
