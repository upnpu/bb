package service

import (
	"fmt"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"gopkg.in/yaml.v3"
)

func normalizeAppStoreComposeImages(app model.App, content []byte) ([]byte, error) {
	if app.Resource != constant.AppResourceRemote {
		return content, nil
	}

	var document yaml.Node
	if err := yaml.Unmarshal(content, &document); err != nil {
		return nil, err
	}
	if len(document.Content) == 0 {
		return content, nil
	}

	services := mappingValue(document.Content[0], "services")
	if services == nil || services.Kind != yaml.MappingNode {
		return content, nil
	}

	changed := false
	for i := 1; i < len(services.Content); i += 2 {
		service := services.Content[i]
		if service.Kind != yaml.MappingNode {
			continue
		}
		image := mappingValue(service, "image")
		if image == nil {
			continue
		}
		if image.Kind == yaml.AliasNode {
			if image.Alias == nil {
				return nil, fmt.Errorf("services.%s.image has an unresolved YAML alias", services.Content[i-1].Value)
			}
			image = image.Alias
		}
		if image.Kind != yaml.ScalarNode || image.Tag != "!!str" {
			return nil, fmt.Errorf("services.%s.image must be a string", services.Content[i-1].Value)
		}
		normalized := dockerHubImageReference(image.Value)
		if normalized != image.Value {
			image.Value = normalized
			changed = true
		}
	}
	if !changed {
		return content, nil
	}

	normalized, err := yaml.Marshal(&document)
	if err != nil {
		return nil, err
	}
	return normalized, nil
}

func mappingValue(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

func dockerHubImageReference(reference string) string {
	if reference == "" || strings.TrimSpace(reference) != reference {
		return reference
	}

	name := reference
	if digest := strings.IndexByte(name, '@'); digest >= 0 {
		name = name[:digest]
	}
	slash := strings.LastIndexByte(name, '/')
	if colon := strings.LastIndexByte(name, ':'); colon > slash {
		name = name[:colon]
	}

	firstSlash := strings.IndexByte(name, '/')
	if firstSlash < 0 {
		if strings.Contains(name, "$") {
			return reference
		}
		return "docker.io/library/" + reference
	}

	registry := name[:firstSlash]
	if registry == "localhost" || strings.ContainsAny(registry, ".:") || strings.Contains(registry, "$") {
		return reference
	}
	return "docker.io/" + reference
}
