package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/dto/response"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/app/task"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/i18n"
	"github.com/1Panel-dev/1Panel/agent/utils/common"
	"github.com/1Panel-dev/1Panel/agent/utils/files"
	"github.com/1Panel-dev/1Panel/agent/utils/req_helper"
	"github.com/1Panel-dev/1Panel/agent/utils/xpack"
	"gorm.io/gorm"
)

var (
	appStoreSyncMu  sync.Mutex
	appStoreSyncing bool
)

func getAppStoreUpdate() (*response.AppUpdateRes, error) {
	res := &response.AppUpdateRes{}
	mysql, err := appRepo.GetFirst(appRepo.WithKey("mysql"))
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if mysql.ID == 0 || !mysql.BatchInstallSupport {
		res.CanUpdate = true
		return res, nil
	}

	versionURL := fmt.Sprintf("%s/%s/1panel.json.version.txt", global.AppRepoURL(), global.CONF.Base.Mode)
	if err := requireOfficialAppStoreURL(versionURL); err != nil {
		return nil, err
	}
	_, versionBytes, err := req_helper.HandleRequest(versionURL, http.MethodGet, constant.TimeOut20s)
	if err != nil {
		return nil, err
	}
	lastModified, err := strconv.Atoi(strings.TrimSpace(string(versionBytes)))
	if err != nil {
		return nil, fmt.Errorf("invalid App Store version marker: %w", err)
	}

	setting, err := NewISettingService().GetSettingInfo()
	if err != nil {
		return nil, err
	}
	if setting.AppStoreSyncStatus == constant.StatusSyncing {
		res.IsSyncing = true
		return res, nil
	}

	if setting.AppStoreLastModified != "" {
		res.AppStoreLastModified, err = strconv.Atoi(setting.AppStoreLastModified)
		if err != nil {
			return nil, fmt.Errorf("invalid stored App Store version marker: %w", err)
		}
	}
	remoteApp, err := appRepo.GetFirst(appRepo.WithResource(constant.AppResourceRemote))
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if appStoreCatalogNeedsSync(remoteApp.ID != 0, setting.AppStoreLastModified, lastModified) {
		res.CanUpdate = true
		return res, nil
	}

	list, err := readAppList()
	if err != nil || list.LastModified != lastModified {
		list, err = getAppList()
	}
	if err != nil {
		return nil, err
	}
	if err := requireSupportedAppStoreVersion(list.Extra.Version, setting.SystemVersion); err != nil {
		return nil, err
	}
	res.AppList = list
	return res, nil
}

func appStoreCatalogNeedsSync(hasRemoteApps bool, storedLastModified string, remoteLastModified int) bool {
	return !hasRemoteApps || storedLastModified == "" || storedLastModified != strconv.Itoa(remoteLastModified)
}

func requireSupportedAppStoreVersion(minimum, current string) error {
	if minimum != "" && current != minimum && !common.CompareVersion(current, minimum) {
		return fmt.Errorf("the current 1Panel version %s is too low for the App Store; minimum version is %s", current, minimum)
	}
	return nil
}

func getAppList() (*dto.AppList, error) {
	indexURL := fmt.Sprintf("%s/%s/1panel.json.zip", global.AppRepoURL(), global.CONF.Base.Mode)
	if err := getAppStoreFile(indexURL); err != nil {
		return nil, err
	}
	return readAppList()
}

func readAppList() (*dto.AppList, error) {
	listPath := filepath.Join(global.Dir.ResourceDir, "1panel.json")
	data, err := os.ReadFile(listPath)
	if err != nil {
		return nil, err
	}
	var list dto.AppList
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	if list.LastModified <= 0 {
		return nil, fmt.Errorf("invalid App Store catalog version")
	}
	return &list, nil
}

func getAppStoreFile(rawURL string) error {
	if err := requireOfficialAppStoreURL(rawURL); err != nil {
		return err
	}
	if err := os.MkdirAll(global.Dir.ResourceDir, constant.DirPerm); err != nil {
		return err
	}
	fileOp := files.NewFileOp()
	filePath := filepath.Join(global.Dir.ResourceDir, filepath.Base(rawURL))
	defer func() {
		if fileOp.Stat(filePath) {
			if err := fileOp.DeleteFile(filePath); err != nil {
				global.LOG.Warnf("[AppStore] remove temporary file %s failed: %v", filePath, err)
			}
		}
	}()
	if err := files.DownloadFileWithProxy(rawURL, filePath); err != nil {
		return err
	}
	return fileOp.Decompress(context.Background(), filePath, global.Dir.ResourceDir, files.SdkZip, "")
}

func (a AppService) syncAppStore(taskID string) error {
	if xpack.MultiNodeProvider.IsUseCustomApp() {
		return nil
	}

	appStoreSyncMu.Lock()
	if appStoreSyncing {
		appStoreSyncMu.Unlock()
		return nil
	}
	appStoreSyncing = true
	appStoreSyncMu.Unlock()

	syncTask, err := task.NewTaskWithOps(i18n.GetMsgByKey("App"), task.TaskSync, task.TaskScopeAppStore, taskID, 0)
	if err != nil {
		appStoreSyncMu.Lock()
		appStoreSyncing = false
		appStoreSyncMu.Unlock()
		return err
	}
	syncTask.AddSubTask(task.GetTaskName(i18n.GetMsgByKey("App"), task.TaskSync, task.TaskScopeAppStore), func(t *task.Task) error {
		return a.syncAppStoreCatalog(t)
	}, nil)

	go func() {
		defer func() {
			appStoreSyncMu.Lock()
			appStoreSyncing = false
			appStoreSyncMu.Unlock()
		}()
		if err := syncTask.Execute(); err != nil {
			global.LOG.Errorf("[AppStore] sync failed: %v", err)
			if updateErr := NewISettingService().Update("AppStoreSyncStatus", constant.StatusError); updateErr != nil {
				global.LOG.Errorf("[AppStore] failed to persist sync error status: %v", updateErr)
			}
		}
	}()
	return nil
}

func SyncRemoteAppStoreIfEmpty() error {
	if global.CONF.Base.IsOffline || xpack.MultiNodeProvider.IsUseCustomApp() {
		return nil
	}
	_, err := appRepo.GetFirst(appRepo.WithResource(constant.AppResourceRemote))
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("check remote App Store catalog: %w", err)
	}
	if err == nil {
		return nil
	}
	settingService := NewISettingService()
	setting, err := settingService.GetSettingInfo()
	if err != nil {
		return fmt.Errorf("read App Store sync status: %w", err)
	}
	if setting.AppStoreSyncStatus == constant.StatusSyncing {
		if err := settingService.Update("AppStoreSyncStatus", constant.StatusError); err != nil {
			return fmt.Errorf("reset interrupted App Store sync status: %w", err)
		}
	}
	return (AppService{}).syncAppStore("")
}

func (a AppService) syncAppStoreCatalog(t *task.Task) error {
	update, err := a.GetAppUpdate()
	if err != nil {
		t.LogFailedWithErr(i18n.GetMsgByKey("CheckAppStoreUpdate"), err)
		return err
	}
	if update.IsSyncing {
		t.Log(i18n.GetMsgByKey("AppStoreIsSyncing"))
		return nil
	}
	if !update.CanUpdate {
		t.Log(i18n.GetMsgByKey("AppStoreIsUpToDate"))
		return nil
	}

	list := update.AppList
	if list == nil {
		list, err = getAppList()
		if err != nil {
			t.LogFailedWithErr(i18n.GetMsgByKey("DownloadAppList"), err)
			return err
		}
	}
	settingService := NewISettingService()
	setting, err := settingService.GetSettingInfo()
	if err != nil {
		return err
	}
	if err := requireSupportedAppStoreVersion(list.Extra.Version, setting.SystemVersion); err != nil {
		return err
	}
	if err := settingService.Update("AppStoreSyncStatus", constant.StatusSyncing); err != nil {
		return err
	}

	if err := syncAppStoreTags(list.Extra); err != nil {
		return err
	}
	oldApps, err := appRepo.GetBy(appRepo.WithResource(constant.AppResourceRemote))
	if err != nil {
		return err
	}
	existingApps, err := appRepo.GetBy()
	if err != nil {
		return err
	}
	reservedKeys := make(map[string]struct{})
	for _, app := range existingApps {
		if app.Resource != constant.AppResourceRemote {
			reservedKeys[app.Key] = struct{}{}
		}
	}
	apps, err := getAppStoreApps(oldApps, list.Apps, setting.SystemVersion, reservedKeys, t)
	if err != nil {
		return err
	}
	if err := syncAppStoreDetails(apps, list.Apps, setting.SystemVersion, global.AppRepoURL(), global.CONF.Base.Mode, t); err != nil {
		return err
	}
	if err := persistAppStoreApps(oldApps, apps); err != nil {
		return err
	}
	if err := settingService.Update("AppStoreLastModified", strconv.Itoa(list.LastModified)); err != nil {
		return err
	}
	if err := settingService.Update("AppStoreSyncStatus", constant.StatusSyncSuccess); err != nil {
		return err
	}
	t.LogSuccess(i18n.GetMsgByKey("AppStore") + " " + i18n.GetMsgByKey("TaskSync"))
	return nil
}

func getAppStoreApps(oldApps []model.App, definitions []dto.AppDefine, systemVersion string, reservedKeys map[string]struct{}, t *task.Task) (map[string]model.App, error) {
	apps := make(map[string]model.App, len(oldApps)+len(definitions))
	for _, app := range oldApps {
		app.Status = constant.AppTakeDown
		for i := range app.Details {
			app.Details[i].Status = constant.AppTakeDown
		}
		apps[app.Key] = app
	}
	for _, definition := range definitions {
		config := definition.AppProperty
		if !isValidAppStorePathSegment(config.Key) {
			t.Logf("skip App Store entry with invalid key %q", config.Key)
			continue
		}
		if _, exists := reservedKeys[config.Key]; exists {
			t.Logf("skip App Store entry %q because a local or custom app uses the same key", config.Key)
			continue
		}
		if config.Version > 0 && common.CompareVersion(strconv.FormatFloat(config.Version, 'f', -1, 64), systemVersion) {
			t.Log(i18n.GetWithName("AppVersionNotMatch", definition.Name))
			continue
		}
		if config.Deprecated > 0 && common.CompareAppVersion(systemVersion, strconv.FormatFloat(config.Deprecated, 'f', -1, 64)) {
			continue
		}

		app := apps[config.Key]
		app.RequiredPanelVersion = config.Version
		app.Resource = constant.AppResourceRemote
		app.Name = definition.Name
		app.Limit = config.Limit
		app.Key = config.Key
		app.ShortDescZh = config.ShortDescZh
		app.ShortDescEn = config.ShortDescEn
		description, err := json.Marshal(config.Description)
		if err != nil {
			return nil, fmt.Errorf("marshal description for App Store app %q: %w", config.Key, err)
		}
		app.Description = string(description)
		app.Website = config.Website
		app.Document = config.Document
		app.Github = config.Github
		app.Type = config.Type
		app.CrossVersionUpdate = config.CrossVersionUpdate
		app.Status = constant.AppNormal
		app.LastModified = definition.LastModified
		app.ReadMe = definition.ReadMe
		app.MemoryRequired = config.MemoryRequired
		app.Architectures = strings.Join(config.Architectures, ",")
		app.BatchInstallSupport = config.BatchInstallSupport
		if isOfficialAppStoreURL(definition.Icon) {
			app.Icon = definition.Icon
		} else if definition.Icon != "" {
			global.LOG.Warnf("[AppStore] ignored non-official icon URL for app %s", config.Key)
		}
		app.TagsKey = append([]string(nil), config.Tags...)
		apps[config.Key] = app
	}
	return apps, nil
}

func syncAppStoreDetails(apps map[string]model.App, definitions []dto.AppDefine, systemVersion, repoURL, mode string, t *task.Task) error {
	for _, definition := range definitions {
		key := definition.AppProperty.Key
		app, exists := apps[key]
		if !exists || app.Status != constant.AppNormal {
			continue
		}
		details := appDetailsForVersions(app.Details, definition.Versions)
		for _, version := range definition.Versions {
			if !isValidAppStorePathSegment(version.Name) {
				t.Logf("skip App Store version %q for app %q because its path segment is invalid", version.Name, key)
				continue
			}
			formBytes, err := json.Marshal(version.AppForm)
			if err != nil {
				return fmt.Errorf("marshal App Store form for %s/%s: %w", key, version.Name, err)
			}
			var form dto.AppForm
			if err := json.Unmarshal(formBytes, &form); err != nil {
				return fmt.Errorf("decode App Store form for %s/%s: %w", key, version.Name, err)
			}
			if appVersionRequiresNewerPanel(form.SupportVersion, systemVersion) {
				detail := details[version.Name]
				detail.Status = constant.AppTakeDown
				details[version.Name] = detail
				continue
			}
			downloadURL := fmt.Sprintf("%s/%s/1panel/%s/%s/%s-%s.tar.gz", repoURL, mode, key, version.Name, key, version.Name)
			detail := details[version.Name]
			if version.LastModified <= 0 || detail.LastModified != version.LastModified ||
				detail.Params != string(formBytes) || detail.DownloadUrl != downloadURL {
				detail.DockerCompose = ""
			}
			detail.Params = string(formBytes)
			detail.DownloadUrl = downloadURL
			detail.Update = true
			detail.LastModified = version.LastModified
			detail.Status = constant.AppNormal
			details[version.Name] = detail
		}
		app.Details = make([]model.AppDetail, 0, len(details))
		for _, detail := range details {
			app.Details = append(app.Details, detail)
		}
		apps[key] = app
	}
	return nil
}

func isValidAppStorePathSegment(value string) bool {
	if value == "" || value == "." || value == ".." || filepath.Base(value) != value || strings.ContainsAny(value, `/\`) {
		return false
	}
	for _, char := range value {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') || strings.ContainsRune("-_.+", char) {
			continue
		}
		return false
	}
	return true
}

func appVersionRequiresNewerPanel(supportVersion float64, systemVersion string) bool {
	return supportVersion > 0 && common.CompareVersion(strconv.FormatFloat(supportVersion, 'f', -1, 64), systemVersion)
}

func appDetailsForVersions(oldDetails []model.AppDetail, versions []dto.AppConfigVersion) map[string]model.AppDetail {
	details := make(map[string]model.AppDetail, len(oldDetails)+len(versions))
	for _, detail := range oldDetails {
		detail.Status = constant.AppTakeDown
		details[detail.Version] = detail
	}
	for _, version := range versions {
		detail := details[version.Name]
		detail.Version = version.Name
		detail.Status = constant.AppNormal
		details[version.Name] = detail
	}
	return details
}

func persistAppStoreApps(oldApps []model.App, apps map[string]model.App) error {
	var (
		newApps, updateApps, deleteApps []model.App
		deleteAppIDs                    []uint
	)
	for _, app := range apps {
		switch {
		case app.ID == 0:
			newApps = append(newApps, app)
		case app.Status == constant.AppTakeDown:
			installs, err := appInstallRepo.ListBy(context.Background(), appInstallRepo.WithAppId(app.ID))
			if err != nil {
				return err
			}
			if len(installs) > 0 {
				updateApps = append(updateApps, app)
			} else {
				deleteApps = append(deleteApps, app)
				deleteAppIDs = append(deleteAppIDs, app.ID)
			}
		default:
			updateApps = append(updateApps, app)
		}
	}

	tx, ctx := getTxAndContext()
	defer tx.Rollback()
	if len(newApps) > 0 {
		if err := appRepo.BatchCreate(ctx, newApps); err != nil {
			return err
		}
	}
	for i := range updateApps {
		if err := appRepo.Save(ctx, &updateApps[i]); err != nil {
			return err
		}
	}
	if len(deleteApps) > 0 {
		if err := appRepo.BatchDelete(ctx, deleteApps); err != nil {
			return err
		}
		if err := appDetailRepo.DeleteByAppIds(ctx, deleteAppIDs); err != nil {
			return err
		}
	}

	var (
		newDetails, updateDetails, deleteDetails []model.AppDetail
		appTags                                  []*model.AppTag
	)
	for _, app := range append(newApps, updateApps...) {
		for _, detail := range app.Details {
			detail.AppId = app.ID
			if detail.ID == 0 {
				newDetails = append(newDetails, detail)
				continue
			}
			if detail.Status == constant.AppTakeDown {
				runtime, err := runtimeRepo.GetFirst(ctx, runtimeRepo.WithDetailId(detail.ID))
				if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
					return err
				}
				installs, err := appInstallRepo.ListBy(ctx, appInstallRepo.WithDetailIdsIn([]uint{detail.ID}))
				if err != nil {
					return err
				}
				if runtime != nil || len(installs) > 0 {
					updateDetails = append(updateDetails, detail)
				} else {
					deleteDetails = append(deleteDetails, detail)
				}
				continue
			}
			updateDetails = append(updateDetails, detail)
		}
	}

	oldAppIDs := make([]uint, 0, len(oldApps))
	for _, app := range oldApps {
		oldAppIDs = append(oldAppIDs, app.ID)
	}
	if len(oldAppIDs) > 0 {
		if err := appTagRepo.DeleteByAppIds(ctx, oldAppIDs); err != nil {
			return err
		}
	}
	tags, err := tagRepo.All()
	if err != nil {
		return err
	}
	tagIDs := make(map[string]uint, len(tags))
	for _, tag := range tags {
		tagIDs[tag.Key] = tag.ID
	}
	for _, app := range append(newApps, updateApps...) {
		for _, key := range app.TagsKey {
			if id, exists := tagIDs[key]; exists {
				appTags = append(appTags, &model.AppTag{AppId: app.ID, TagId: id})
			}
		}
	}
	if len(newDetails) > 0 {
		if err := appDetailRepo.BatchCreate(ctx, newDetails); err != nil {
			return err
		}
	}
	for _, detail := range updateDetails {
		if err := appDetailRepo.Update(ctx, detail); err != nil {
			return err
		}
	}
	if len(deleteDetails) > 0 {
		if err := appDetailRepo.BatchDelete(ctx, deleteDetails); err != nil {
			return err
		}
	}
	if len(appTags) > 0 {
		if err := appTagRepo.BatchCreate(ctx, appTags); err != nil {
			return err
		}
	}
	return tx.Commit().Error
}

func syncAppStoreTags(properties dto.ExtraProperties) error {
	tx, ctx := getTxAndContext()
	defer tx.Rollback()
	localTags, err := tagRepo.All()
	if err != nil {
		return err
	}
	localByKey := make(map[string]*model.Tag, len(localTags))
	for i := range localTags {
		localByKey[localTags[i].Key] = &localTags[i]
	}
	for _, remote := range properties.Tags {
		if remote.Key == "" {
			continue
		}
		translations, err := json.Marshal(remote.Locales)
		if err != nil {
			return err
		}
		if local, exists := localByKey[remote.Key]; exists {
			if local.Name == remote.Name && local.Sort == remote.Sort && local.Translations == string(translations) {
				continue
			}
			local.Name = remote.Name
			local.Sort = remote.Sort
			local.Translations = string(translations)
			if err := tagRepo.Save(ctx, local); err != nil {
				return err
			}
			continue
		}
		tag := &model.Tag{Key: remote.Key, Name: remote.Name, Sort: remote.Sort, Translations: string(translations)}
		if err := tagRepo.Create(ctx, tag); err != nil {
			return err
		}
	}
	return tx.Commit().Error
}
