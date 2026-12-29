package service

import (
	"testing"

	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"gopkg.in/yaml.v3"
)

func TestNormalizeAppStoreComposeImages(t *testing.T) {
	const compose = `services:
  library:
    image: nginx:1.27
  vendor:
    image: acme/widget:${TAG}
  ghcr:
    image: ghcr.io/acme/widget:latest
  private:
    image: registry.example:5000/acme/widget:latest
  dynamic:
    image: ${IMAGE}
  anchored:
    image: &shared nginx:stable
  alias:
    image: *shared
`
	app := model.App{Resource: constant.AppResourceRemote}
	normalized, err := normalizeAppStoreComposeImages(app, []byte(compose))
	if err != nil {
		t.Fatal(err)
	}

	var document struct {
		Services map[string]struct {
			Image string `yaml:"image"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(normalized, &document); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"library":  "docker.io/library/nginx:1.27",
		"vendor":   "docker.io/acme/widget:${TAG}",
		"ghcr":     "ghcr.io/acme/widget:latest",
		"private":  "registry.example:5000/acme/widget:latest",
		"dynamic":  "${IMAGE}",
		"anchored": "docker.io/library/nginx:stable",
		"alias":    "docker.io/library/nginx:stable",
	}
	for service, expected := range want {
		if got := document.Services[service].Image; got != expected {
			t.Errorf("services.%s.image = %q, want %q", service, got, expected)
		}
	}
}

func TestNormalizeAppStoreComposeImagesLeavesOtherSourcesUntouched(t *testing.T) {
	const compose = "services:\n  app:\n    image: nginx:latest\n"
	for _, resource := range []string{constant.AppResourceLocal, constant.AppResourceCustom} {
		t.Run(resource, func(t *testing.T) {
			normalized, err := normalizeAppStoreComposeImages(model.App{Resource: resource}, []byte(compose))
			if err != nil {
				t.Fatal(err)
			}
			if string(normalized) != compose {
				t.Fatalf("non-AppStore compose changed: %s", normalized)
			}
		})
	}
}
