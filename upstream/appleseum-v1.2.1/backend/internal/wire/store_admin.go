package wire

import (
	"strings"

	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/storeindex"
)

const (
	StoreTokenNone StoreTokenSource = "none"
	StoreTokenDb   StoreTokenSource = "db"
	StoreTokenEnv  StoreTokenSource = "env"

	StoreAddSyncing   StoreAddStage = "syncing"
	StoreAddPreparing StoreAddStage = "preparing"
	StoreAddUploading StoreAddStage = "uploading"
	StoreAddUpdating  StoreAddStage = "updating"
	StoreAddDone      StoreAddStage = "done"
)

const (
	maxStoreTokenInputBytes = 4_096
	maxStoreRepoPartBytes   = 100
	maxAliasesCount         = 64
	maxMembershipCount      = 512
	maxTagWeight            = 1_000_000
	maxItemCategoriesCount  = 32
	maxItemTagsCount        = 32
	maxLocalizedEntries     = 16
	maxDescriptionLength    = 4_096
)

// StoreTokenSource identifies where the active GitHub token for a store comes from.
type StoreTokenSource string

// StoreTokenSources enumerates valid StoreTokenSource values for schema generation.
var StoreTokenSources = []StoreTokenSource{StoreTokenNone, StoreTokenDb, StoreTokenEnv}

// StoreRepoRef identifies a GitHub repository in owner/repo form.
type StoreRepoRef struct {
	Owner string `json:"owner"`
	Repo  string `json:"repo"`
}

// Validate checks owner and repo path segments.
func (r StoreRepoRef) Validate() error {
	if !ValidRepoPart(r.Owner) || !ValidRepoPart(r.Repo) {
		return fault.InvalidRequest
	}
	return nil
}

// ValidRepoPart reports whether s is a safe single GitHub owner or repository name segment.
func ValidRepoPart(s string) bool {
	if s == "" || s == "." || s == ".." || len(s) > maxStoreRepoPartBytes {
		return false
	}
	for i := range len(s) {
		c := s[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.'
		if !ok {
			return false
		}
	}
	return true
}

// StoreRepoSummary summarizes one configured store workspace.
type StoreRepoSummary struct {
	Owner           string           `json:"owner"`
	Repo            string           `json:"repo"`
	Id              string           `json:"id"`
	HasToken        bool             `json:"hasToken"`
	TokenSource     StoreTokenSource `json:"tokenSource"`
	ReleaseId       string           `json:"releaseId"`
	HasDraft        bool             `json:"hasDraft"`
	HasLocalChanges bool             `json:"hasLocalChanges"`
	PendingUploads  int              `json:"pendingUploads"`
	SyncedAt        string           `json:"syncedAt"`
}

// StoreList lists configured store workspaces and the default repository slug.
type StoreList struct {
	Stores  []StoreRepoSummary `json:"stores"`
	DefRepo string             `json:"defRepo"`
}

// StoreTokenRequest submits a GitHub Fine-grained PAT to store encrypted for a repo.
type StoreTokenRequest struct {
	Token string `json:"token"`
}

// Validate checks the submitted token length and absence of control characters.
func (r StoreTokenRequest) Validate() error {
	trimmed := strings.TrimSpace(r.Token)
	if trimmed == "" || !Text(trimmed, maxStoreTokenInputBytes) {
		return fault.InvalidRequest
	}
	return nil
}

// StoreTokenCheckResult reports token authentication and write-permission status for a repo.
type StoreTokenCheckResult struct {
	Ok       bool   `json:"ok"`
	CanWrite bool   `json:"canWrite"`
	Login    string `json:"login"`
	Error    string `json:"error,omitempty"`
}

// StoreOverview represents the synced store state for the admin UI without ever exposing secrets.
type StoreOverview struct {
	Owner             string                 `json:"owner"`
	Repo              string                 `json:"repo"`
	HasToken          bool                   `json:"hasToken"`
	TokenSource       StoreTokenSource       `json:"tokenSource"`
	HasDraft          bool                   `json:"hasDraft"`
	HasLocalChanges   bool                   `json:"hasLocalChanges"`
	PendingUploads    int                    `json:"pendingUploads"`
	DraftReleaseId    string                 `json:"draftReleaseId"`
	DraftTag          string                 `json:"draftTag"`
	DraftUrl          string                 `json:"draftUrl,omitempty"`
	LatestTag         string                 `json:"latestTag"`
	LatestUrl         string                 `json:"latestUrl,omitempty"`
	SyncedAt          string                 `json:"syncedAt"`
	ReleaseNotes      string                   `json:"releaseNotes"`
	Diff              storeindex.ReleaseDiff   `json:"diff"`
	Changes           storeindex.EntityChanges `json:"changes"`
	Index             *storeindex.Index        `json:"index"`
	DraftVersionPaths []string               `json:"draftVersionPaths"`
	Push              *StorePushStatus       `json:"push"`
}

// StorePushStatus describes an active background draft push for a store repository.
type StorePushStatus struct {
	Stage     StoreAddStage `json:"stage"`
	Progress  int           `json:"progress"`
	Sent      int64         `json:"sent,omitempty"`
	Total     int64         `json:"total,omitempty"`
	FileIndex int           `json:"fileIndex,omitempty"`
	FileCount int           `json:"fileCount,omitempty"`
}

// StoreCheckResult summarizes validation checks for a candidate IPA.
type StoreCheckResult struct {
	Valid         bool                     `json:"valid"`
	BundleId      string                   `json:"bundleId"`
	AppId         uint64                   `json:"appId"`
	Name          string                   `json:"name"`
	ArtistName    string                   `json:"artistName"`
	DeveloperUrl  string                   `json:"developerUrl,omitempty"`
	Version       string                   `json:"version"`
	Build         string                   `json:"build"`
	MinOs         string                   `json:"minOs"`
	ReleasedAt    string                   `json:"releasedAt,omitempty"`
	CdHash        string                   `json:"cdHash"`
	Size          uint64                   `json:"size"`
	Errors        []string                 `json:"errors"`
	Warnings      []string                 `json:"warnings"`
	DuplicateKind storeindex.DuplicateKind `json:"duplicateKind,omitempty"`
	NeedsRepack   bool                     `json:"needsRepack"`
}

// StoreIconUploadResult returns the normalized <16-hex>.png filename stored for a store repository.
type StoreIconUploadResult struct {
	Icon string `json:"icon"`
}

// StoreAddOptions configures adding a candidate IPA to the store draft release.
type StoreAddOptions struct {
	ProductId        string   `json:"productId,omitempty"`
	CategoryIds      []string `json:"categoryIds,omitempty"`
	TagIds           []string `json:"tagIds,omitempty"`
	Country          string   `json:"country,omitempty"`
	AllowSameVersion bool     `json:"allowSameVersion,omitempty"`
}

// Validate checks optional product, category, tag, and country fields.
func (o StoreAddOptions) Validate() error {
	if (o.ProductId != "" && !storeindex.ValidProductId(o.ProductId)) ||
		!validIdList(o.CategoryIds, maxItemCategoriesCount, storeindex.ValidCategoryId) ||
		!validIdList(o.TagIds, maxItemTagsCount, storeindex.ValidTagId) {
		return fault.InvalidRequest
	}
	if country := storeindex.NormalizeCountryCode(o.Country); country != "" && !storeindex.ValidCountryCode(country) {
		return fault.InvalidRequest
	}
	return nil
}

// StoreCategorySaveRequest creates or updates a catalog category keyed by slug id.
type StoreCategorySaveRequest struct {
	PrevId   string                   `json:"prevId,omitempty"`
	Id       string                   `json:"id"`
	Name     storeindex.LocalizedText `json:"name"`
	Aliases  []string                 `json:"aliases"`
	Products []string                 `json:"products,omitempty"`
	Bundles  []string                 `json:"bundles,omitempty"`
}

// Validate checks slug identifiers, required localized display name, membership references, and alias bounds.
func (r StoreCategorySaveRequest) Validate() error {
	id := strings.ToLower(strings.TrimSpace(r.Id))
	prevId := strings.ToLower(strings.TrimSpace(r.PrevId))
	if (prevId != "" && !storeindex.ValidCategoryId(prevId)) ||
		!storeindex.ValidCategoryId(id) ||
		len(r.Aliases) > maxAliasesCount ||
		!validIdList(r.Products, maxMembershipCount, storeindex.ValidProductId) ||
		!validIdList(r.Bundles, maxMembershipCount, validBundleId) {
		return fault.InvalidRequest
	}
	if err := validLocalizedText(r.Name, maxNameLength); err != nil {
		return err
	}
	return validStringList(r.Aliases, maxNameLength)
}

// StoreProductSaveRequest creates or updates a store product and its attached bundles.
type StoreProductSaveRequest struct {
	Id         string   `json:"id,omitempty"`
	Name       string   `json:"name"`
	Aliases    []string `json:"aliases"`
	Icon       string   `json:"icon"`
	Country    string   `json:"country"`
	Categories []string `json:"categories"`
	Tags       []string `json:"tags"`
	Bundles    []string `json:"bundles"`
}

// Validate checks product fields, reference bounds, icon filename, and country code.
func (r StoreProductSaveRequest) Validate() error {
	name := strings.TrimSpace(r.Name)
	country := storeindex.NormalizeCountryCode(r.Country)
	if (r.Id != "" && !storeindex.ValidProductId(r.Id)) ||
		(name != "" && !Text(name, maxNameLength)) ||
		(r.Icon != "" && !storeindex.ValidIconName(r.Icon)) ||
		(country != "" && !storeindex.ValidCountryCode(country)) ||
		len(r.Aliases) > maxAliasesCount ||
		!validIdList(r.Categories, maxItemCategoriesCount, storeindex.ValidCategoryId) ||
		!validIdList(r.Tags, maxItemTagsCount, storeindex.ValidTagId) ||
		!validIdList(r.Bundles, maxMembershipCount, validBundleId) {
		return fault.InvalidRequest
	}
	if err := validStringList(r.Aliases, maxNameLength); err != nil {
		return err
	}
	var missing []string
	if name == "" {
		missing = append(missing, "name")
	}
	if strings.TrimSpace(r.Icon) == "" {
		missing = append(missing, "icon")
	}
	if country == "" {
		missing = append(missing, "country")
	}
	if len(r.Categories) == 0 {
		missing = append(missing, "categories")
	}
	if len(missing) > 0 {
		return &fault.DetailError{Code: fault.StoreInvalidProduct, Fields: missing}
	}
	return nil
}

// StoreTagSaveRequest creates or updates a public tag and its attached products and bundles.
type StoreTagSaveRequest struct {
	Id       string                   `json:"id,omitempty"`
	Name     storeindex.LocalizedText `json:"name"`
	Aliases  []string                 `json:"aliases"`
	Color    storeindex.TagColor      `json:"color"`
	Weight   int                      `json:"weight"`
	Products []string                 `json:"products"`
	Bundles  []string                 `json:"bundles"`
}

// Validate checks tag identifier/name, palette color, weight bounds, product/bundle references, and aliases.
func (r StoreTagSaveRequest) Validate() error {
	if (r.Id != "" && !storeindex.ValidTagId(r.Id)) ||
		!storeindex.ValidTagColor(r.Color) ||
		r.Weight < -maxTagWeight || r.Weight > maxTagWeight ||
		len(r.Aliases) > maxAliasesCount ||
		!validIdList(r.Products, maxMembershipCount, storeindex.ValidProductId) ||
		!validIdList(r.Bundles, maxMembershipCount, validBundleId) {
		return fault.InvalidRequest
	}
	if err := validLocalizedText(r.Name, maxNameLength); err != nil {
		return err
	}
	return validStringList(r.Aliases, maxNameLength)
}

// StoreBundleUpdateRequest updates manual product link, display name, country, categories, tags, aliases, and description for one bundle.
type StoreBundleUpdateRequest struct {
	ProductId   string                   `json:"productId"`
	Name        string                   `json:"name,omitempty"`
	Country     string                   `json:"country"`
	Categories  []string                 `json:"categories"`
	Tags        []string                 `json:"tags"`
	Aliases     []string                 `json:"aliases"`
	Description storeindex.LocalizedText `json:"description,omitempty"`
}

// Validate checks bundle edit payload fields.
func (r StoreBundleUpdateRequest) Validate() error {
	if r.ProductId != "" && !storeindex.ValidProductId(r.ProductId) {
		return fault.InvalidRequest
	}
	if r.Name != "" {
		trimmed := strings.TrimSpace(r.Name)
		if trimmed == "" || !Text(trimmed, maxNameLength) {
			return fault.InvalidRequest
		}
	}
	if country := storeindex.NormalizeCountryCode(r.Country); country != "" && !storeindex.ValidCountryCode(country) {
		return fault.InvalidRequest
	}
	if len(r.Aliases) > maxAliasesCount ||
		!validIdList(r.Categories, maxItemCategoriesCount, storeindex.ValidCategoryId) ||
		!validIdList(r.Tags, maxItemTagsCount, storeindex.ValidTagId) {
		return fault.InvalidRequest
	}
	if err := validStringList(r.Aliases, maxNameLength); err != nil {
		return err
	}
	return validOptionalLocalizedMultilineText(r.Description, maxDescriptionLength)
}

func validLocalizedText(m storeindex.LocalizedText, maxLen int) error {
	return validLocalizedMap(m, maxLen, false, Text)
}

func validOptionalLocalizedMultilineText(m storeindex.LocalizedText, maxLen int) error {
	if len(m) == 0 {
		return nil
	}
	return validLocalizedMap(m, maxLen, true, MultilineText)
}

func validLocalizedMap(m storeindex.LocalizedText, maxLen int, allowEmpty bool, checkText func(string, int) bool) error {
	if len(m) == 0 {
		if allowEmpty {
			return nil
		}
		return fault.InvalidRequest
	}
	if len(m) > maxLocalizedEntries {
		return fault.InvalidRequest
	}
	seen := make(map[string]struct{}, len(m))
	nonEmpty := 0
	for k, v := range m {
		nk := strings.ToLower(strings.TrimSpace(k))
		if !storeindex.ValidLangCode(nk) {
			return fault.InvalidRequest
		}
		if _, dup := seen[nk]; dup {
			return fault.InvalidRequest
		}
		seen[nk] = struct{}{}
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			continue
		}
		if !checkText(trimmed, maxLen) {
			return fault.InvalidRequest
		}
		nonEmpty++
	}
	if !allowEmpty && nonEmpty == 0 {
		return fault.InvalidRequest
	}
	return nil
}

func validStringList(items []string, maxLen int) error {
	for _, item := range items {
		if !Text(item, maxLen) {
			return fault.InvalidRequest
		}
	}
	return nil
}

// StorePublishResult summarizes the newly published GitHub release.
type StorePublishResult struct {
	ReleaseId string `json:"releaseId"`
	Url       string `json:"url"`
}

// StoreAddStage identifies the server-side phase while adding an IPA to a store draft release.
type StoreAddStage string

// StoreAddStages enumerates valid StoreAddStage values for schema generation.
var StoreAddStages = []StoreAddStage{StoreAddSyncing, StoreAddPreparing, StoreAddUploading, StoreAddUpdating, StoreAddDone}

// StoreAddEvent streams server-side stage and byte progress while adding or pushing IPAs.
type StoreAddEvent struct {
	Stage     StoreAddStage  `json:"stage"`
	Progress  int            `json:"progress"`
	Sent      int64          `json:"sent,omitempty"`
	Total     int64          `json:"total,omitempty"`
	FileIndex int            `json:"fileIndex,omitempty"`
	FileCount int            `json:"fileCount,omitempty"`
	Overview  *StoreOverview `json:"overview,omitempty"`
	Error     fault.Code     `json:"error,omitempty"`
}
