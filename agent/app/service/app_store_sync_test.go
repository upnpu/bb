package service

import (
	"testing"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/app/task"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/sirupsen/logrus"
)

func TestSyncAppStoreDetailsBuildsOfficialPackageURLs(t *testing.T) {
	apps := map[string]model.App{
		"demo": {
			Key:      "demo",
			Resource: constant.AppResourceRemote,
			Status:   constant.AppNormal,
			Details: []model.AppDetail{
				{ID: 1, Version: "1.2.3", LastModified: 10, DockerCompose: "old compose", Status: constant.AppNormal},
				{ID: 2, Version: "9.0.0", Status: constant.AppNormal},
			},
		},
	}
	definition := dto.AppDefine{
		AppProperty: dto.AppProperty{Key: "demo"},
		Versions: []dto.AppConfigVersion{
			{
				Name: "1.2.3", LastModified: 11,
				AppForm: map[string]interface{}{"formFields": []interface{}{}, "supportVersion": 0},
			},
			{
				Name:    "9.0.0",
				AppForm: map[string]interface{}{"formFields": []interface{}{}, "supportVersion": 9},
			},
		},
	}
	if err := syncAppStoreDetails(
		apps,
		[]dto.AppDefine{definition},
		"2.0.0",
		"https://apps-assets.fit2cloud.com",
		"stable",
		&task.Task{Logger: logrus.New()},
	); err != nil {
		t.Fatal(err)
	}

	details := apps["demo"].Details
	if len(details) != 2 {
		t.Fatalf("unexpected details: %+v", details)
	}
	var current, unsupported *model.AppDetail
	for i := range details {
		switch details[i].Version {
		case "1.2.3":
			current = &details[i]
		case "9.0.0":
			unsupported = &details[i]
		}
	}
	if current == nil || current.DownloadUrl != "https://apps-assets.fit2cloud.com/stable/1panel/demo/1.2.3/demo-1.2.3.tar.gz" ||
		current.LastModified != 11 || !current.Update || current.DockerCompose != "" {
		t.Fatalf("App Store package metadata was not refreshed: %+v", current)
	}
	if unsupported == nil || unsupported.Status != constant.AppTakeDown {
		t.Fatalf("unsupported panel version was not marked unavailable: %+v", unsupported)
	}
}

func TestAppStoreCatalogNeedsSyncWhenEmpty(t *testing.T) {
	tests := []struct {
		name               string
		hasRemoteApps      bool
		storedLastModified string
		remoteLastModified int
		want               bool
	}{
		{name: "empty catalog with matching marker", storedLastModified: "42", remoteLastModified: 42, want: true},
		{name: "missing marker", hasRemoteApps: true, remoteLastModified: 42, want: true},
		{name: "changed marker", hasRemoteApps: true, storedLastModified: "41", remoteLastModified: 42, want: true},
		{name: "current catalog", hasRemoteApps: true, storedLastModified: "42", remoteLastModified: 42, want: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := appStoreCatalogNeedsSync(test.hasRemoteApps, test.storedLastModified, test.remoteLastModified); got != test.want {
				t.Fatalf("appStoreCatalogNeedsSync() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestAppStoreSyncPreservesLocalKeyCollisions(t *testing.T) {
	oldRemote := model.App{
		BaseModel: model.BaseModel{ID: 10},
		Key:       "shared-key",
		Name:      "Old Remote",
		Resource:  constant.AppResourceRemote,
		Status:    constant.AppNormal,
		Details:   []model.AppDetail{{Version: "1.0", Status: constant.AppNormal}},
	}
	definition := dto.AppDefine{
		Name: "New Remote",
		AppProperty: dto.AppProperty{
			Key:  "shared-key",
			Type: "website",
		},
	}
	apps, err := getAppStoreApps(
		[]model.App{oldRemote},
		[]dto.AppDefine{definition},
		"1.0.0",
		map[string]struct{}{"shared-key": {}},
		&task.Task{Logger: logrus.New()},
	)
	if err != nil {
		t.Fatal(err)
	}
	app := apps["shared-key"]
	if app.Name != oldRemote.Name || app.Status != constant.AppTakeDown {
		t.Fatalf("remote catalog overwrote a local-key collision: %+v", app)
	}
	if len(app.Details) != 1 || app.Details[0].Status != constant.AppTakeDown {
		t.Fatalf("versions of the removed remote app were not marked unavailable: %+v", app.Details)
	}
}

func TestAppStorePathSegmentValidation(t *testing.T) {
	for _, value := range []string{"nginx", "phpMyAdmin", "1.2.3", "release+build_1"} {
		if !isValidAppStorePathSegment(value) {
			t.Errorf("valid App Store path segment %q was rejected", value)
		}
	}
	for _, value := range []string{"", ".", "..", "../other", `..\other`, "one?two", "one#two", "%2e%2e"} {
		if isValidAppStorePathSegment(value) {
			t.Errorf("invalid App Store path segment %q was accepted", value)
		}
	}
}
