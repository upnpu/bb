package service

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/dto/request"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/gin-gonic/gin"
	"gopkg.in/yaml.v3"
)

func TestOfficialRemoteAppCatalogIsAvailable(t *testing.T) {
	db := iconSyncDB(t)
	apps := []model.App{
		{Key: "remote-demo", Name: "Remote Demo", Type: "website", Resource: constant.AppResourceRemote, Status: constant.AppNormal},
		{Key: "local-demo", Name: "Local Demo", Type: "website", Resource: constant.AppResourceLocal},
		{Key: "custom-demo", Name: "Custom Demo", Type: "website", Resource: constant.AppResourceCustom},
	}
	if err := db.Create(&apps).Error; err != nil {
		t.Fatal(err)
	}
	detail := model.AppDetail{
		AppId: apps[0].ID, Version: "1.0", Params: "{}", Status: constant.AppNormal,
		DockerCompose: "services:\n  app:\n    image: vendor/app:1.0\n",
	}
	if err := db.Create(&detail).Error; err != nil {
		t.Fatal(err)
	}
	removedDetail := model.AppDetail{AppId: apps[0].ID, Version: "0.9", Params: "{}", Status: constant.AppTakeDown}
	if err := db.Create(&removedDetail).Error; err != nil {
		t.Fatal(err)
	}
	tags := []model.Tag{{Key: "remote-only"}, {Key: "local-visible"}}
	if err := db.Create(&tags).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]model.AppTag{
		{AppId: apps[0].ID, TagId: tags[0].ID},
		{AppId: apps[1].ID, TagId: tags[1].ID},
	}).Error; err != nil {
		t.Fatal(err)
	}

	service := AppService{}
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	page, err := service.PageApp(ctx, request.AppSearch{PageInfo: dto.PageInfo{Page: 1, PageSize: 10}})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 3 || len(page.Items) != 3 {
		t.Fatalf("remote catalog app missing: total=%d items=%+v", page.Total, page.Items)
	}
	remotePage, err := service.PageApp(ctx, request.AppSearch{Resource: constant.AppResourceRemote, PageInfo: dto.PageInfo{Page: 1, PageSize: 10}})
	if err != nil || len(remotePage.Items) != 1 || remotePage.Items[0].Key != "remote-demo" {
		t.Fatalf("explicit remote catalog query failed: %+v, %v", remotePage, err)
	}
	appTags, err := service.GetAppTags(ctx)
	if err != nil || len(appTags) != 2 {
		t.Fatalf("remote app tags were not exposed: %+v, %v", appTags, err)
	}
	appInfo, err := service.GetApp(ctx, "remote-demo")
	if err != nil {
		t.Fatalf("remote app details were not exposed: %v", err)
	}
	if len(appInfo.Versions) != 1 || appInfo.Versions[0] != detail.Version {
		t.Fatalf("unavailable App Store versions were exposed: %+v", appInfo.Versions)
	}
	appDetail, err := service.GetAppDetail(apps[0].ID, detail.Version, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := appDetail.DockerCompose; !containsComposeImage(got, "docker.io/vendor/app:1.0") {
		t.Fatalf("App Store image source was not normalized: %s", got)
	}
	if !containsComposeImage(appDetail.AppDetail.DockerCompose, "docker.io/vendor/app:1.0") {
		t.Fatalf("embedded App Store detail was not normalized: %s", appDetail.AppDetail.DockerCompose)
	}
	if _, err := service.GetAppDetailByID(detail.ID); err != nil {
		t.Fatalf("remote app detail ID was not available: %v", err)
	}
	if _, err := service.GetAppDetailByID(removedDetail.ID); err == nil {
		t.Fatal("taken-down App Store detail was still available")
	}
	if got, err := service.GetAppDetailByKey(apps[0].Key, detail.Version); err != nil || got.ID != detail.ID {
		t.Fatalf("remote app detail lookup failed: %+v, %v", got, err)
	}
	update, err := service.GetAppUpdate()
	if err != nil || !update.CanUpdate {
		t.Fatalf("initial remote App Store update check failed: %+v, %v", update, err)
	}
}

func TestRemoteAppUpgradeUsesOfficialCompose(t *testing.T) {
	db := iconSyncDB(t)
	app := model.App{Key: "remote-installed", Name: "Remote Installed", Type: "website", Resource: constant.AppResourceRemote}
	if err := db.Create(&app).Error; err != nil {
		t.Fatal(err)
	}
	oldDetail := model.AppDetail{
		AppId: app.ID, Version: "1.0", Params: "{}", Status: constant.AppNormal,
		DockerCompose: "services:\n  app:\n    image: vendor/app:1.0\n",
	}
	newDetail := model.AppDetail{
		AppId: app.ID, Version: "1.1", Params: "{}", Status: constant.AppNormal,
		DockerCompose: "services:\n  app:\n    image: vendor/app:1.1\n",
	}
	if err := db.Create(&oldDetail).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&newDetail).Error; err != nil {
		t.Fatal(err)
	}
	install := model.AppInstall{
		Name: "remote-installed", AppId: app.ID, AppDetailId: oldDetail.ID, Version: oldDetail.Version,
		Env: "{}", DockerCompose: oldDetail.DockerCompose, Status: constant.StatusRunning,
		ContainerName: "remote-installed", ServiceName: "app",
	}
	if err := db.Create(&install).Error; err != nil {
		t.Fatal(err)
	}

	service := NewIAppInstalledService()
	versions, err := service.GetUpdateVersions(request.AppUpdateVersion{AppInstallID: install.ID})
	if err != nil || len(versions) != 1 || versions[0].Version != "1.1" {
		t.Fatalf("remote update versions were not available: %+v, %v", versions, err)
	}
	if !containsComposeImage(versions[0].DockerCompose, "docker.io/vendor/app:1.1") {
		t.Fatalf("upgrade Compose did not use the normalized source: %s", versions[0].DockerCompose)
	}
	config, err := service.GetParams(install.ID)
	if err != nil || config.RawCompose != install.DockerCompose || !config.IsEdit {
		t.Fatalf("installed app config was not served from its saved Compose: %+v, %v", config, err)
	}
}

func TestRemoteAppIconOnlyUsesOfficialAppStoreHost(t *testing.T) {
	db := iconSyncDB(t)
	iconURL := "https://" + global.AppRepoHostCN + "/icons/icon.png"
	app := model.App{Key: "remote-icon", Resource: constant.AppResourceRemote, Icon: iconURL}
	if err := db.Create(&app).Error; err != nil {
		t.Fatal(err)
	}
	_, source, _, err := (AppService{}).GetAppIcon(app.Key)
	if err != nil || source != iconURL {
		t.Fatalf("official remote icon was not served: source=%q err=%v", source, err)
	}
	installed, err := handleInstalled([]model.AppInstall{{App: app, Status: constant.StatusRunning}}, false, false, false)
	if err != nil || len(installed) != 1 || installed[0].Icon != iconURL {
		t.Fatalf("installed remote app did not expose its official icon: %+v, %v", installed, err)
	}

	app.Icon = "https://apps-assets.example/icon.png"
	if err := db.Model(&app).UpdateColumn("icon", app.Icon).Error; err != nil {
		t.Fatal(err)
	}
	if _, source, _, err := (AppService{}).GetAppIcon(app.Key); err == nil || source != "" {
		t.Fatalf("untrusted remote icon was accepted: source=%q err=%v", source, err)
	}
}

func containsComposeImage(compose, image string) bool {
	var decoded struct {
		Services map[string]struct {
			Image string `yaml:"image"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(compose), &decoded); err != nil {
		return false
	}
	for _, service := range decoded.Services {
		if service.Image == image {
			return true
		}
	}
	return false
}
