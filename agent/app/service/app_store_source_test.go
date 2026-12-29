package service

import "testing"

func TestOfficialAppStoreURLValidation(t *testing.T) {
	for _, source := range []string{
		"https://apps-assets.fit2cloud.com/stable/1panel.json.zip",
		"https://apps.1panel.pro/intl/1panel.json.zip",
	} {
		if err := requireOfficialAppStoreURL(source); err != nil {
			t.Errorf("official source %q was rejected: %v", source, err)
		}
	}
	for _, source := range []string{
		"http://apps-assets.fit2cloud.com/stable/1panel.json.zip",
		"https://apps-assets.fit2cloud.com.evil.example/stable/1panel.json.zip",
		"https://apps-assets.fit2cloud.com:8443/stable/1panel.json.zip",
		"https://user@apps-assets.fit2cloud.com/stable/1panel.json.zip",
		"https://evil.example/stable/1panel.json.zip",
	} {
		if err := requireOfficialAppStoreURL(source); err == nil {
			t.Errorf("untrusted source %q was accepted", source)
		}
	}
}

func TestAppDownloadURLOnlyAcceptsOfficialSource(t *testing.T) {
	if _, err := appDownloadURL("https://evil.example/app.tar.gz", "42"); err == nil {
		t.Fatal("untrusted package URL was accepted")
	}
	got, err := appDownloadURL("https://apps-assets.fit2cloud.com/stable/1panel/demo/1.0/demo-1.0.tar.gz", "42")
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://apps-assets.fit2cloud.com/stable/1panel/demo/1.0/demo-1.0.tar.gz?v=42" {
		t.Fatalf("unexpected package URL %q", got)
	}
}
