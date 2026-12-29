package service

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/global"
)

func isOfficialAppStoreURL(rawURL string) bool {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Opaque != "" {
		return false
	}
	if parsed.Port() != "" && parsed.Port() != "443" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	return host == global.AppRepoHostCN || host == global.AppRepoHostIntl
}

func requireOfficialAppStoreURL(rawURL string) error {
	if !isOfficialAppStoreURL(rawURL) {
		return fmt.Errorf("application source URL is not an official 1Panel App Store URL")
	}
	return nil
}
