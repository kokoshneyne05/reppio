package wire

import (
	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/storeindex"
)

// Page is one keyset page of a list; Total counts every matching row.
type Page[T any] struct {
	Total    int64 `json:"total"`
	Items    []T   `json:"items"`
	Next     bool  `json:"next"`
	Previous bool  `json:"previous"`
}

// Filter matches every row a list shows with these settings. Delisted
// applies to the catalog, Mine to the library, and Countries/Categories/Tags
// to the store catalog; shares match by text only.
type Filter struct {
	Query      string   `json:"query"`
	Delisted   bool     `json:"delisted"`
	Mine       bool     `json:"mine"`
	Countries  []string `json:"countries,omitempty"`
	Categories []string `json:"categories,omitempty"`
	Tags       []string `json:"tags,omitempty"`
}

// Selection names rows by id or by a filter, never both.
type Selection struct {
	Ids    []string `json:"ids"`
	Filter *Filter  `json:"filter"`
}

type LibraryItem struct {
	Cursor       string         `json:"cursor"`
	CanManage    bool           `json:"canManage"`
	CanRetry     bool           `json:"canRetry"`
	Source       PackageSource  `json:"source"`
	SourceStore  string         `json:"sourceStore"`
	Bundle       string         `json:"bundle"`
	ProductId    string         `json:"productId"`
	BundleName   string         `json:"bundleName"`
	Tags         []StoreTag     `json:"tags"`
	Icon         string         `json:"icon"`
	Status       DownloadStatus `json:"status"`
	Received     int64          `json:"received"`
	Total        int64          `json:"total"`
	Speed        float64        `json:"speed"`
	Error        fault.Code     `json:"error"`
	Id           string         `json:"id"`
	AppId        string         `json:"appId"`
	Name         string         `json:"name"`
	Version      string         `json:"version"`
	MinimumOs    string         `json:"minimumOs"`
	ReleasedAt   string         `json:"releasedAt"`
	VersionCount int            `json:"versionCount"`
	Size         int64          `json:"size"`
	CreatedAt    string         `json:"createdAt"`
}

type LibraryPage = Page[LibraryItem]

type LibraryVersion struct {
	Id          string        `json:"id"`
	Name        string        `json:"name"`
	Bundle      string        `json:"bundle"`
	Icon        string        `json:"icon"`
	Source      PackageSource `json:"source"`
	SourceStore string        `json:"sourceStore"`
	Version     string        `json:"version"`
	MinimumOs   string        `json:"minimumOs"`
	ReleasedAt  string        `json:"releasedAt"`
	Size        int64         `json:"size"`
	CreatedAt   string        `json:"createdAt"`
	CanManage   bool          `json:"canManage"`
}

type LibraryVersionsRequest struct {
	Ids  []string `json:"ids"`
	Mine bool     `json:"mine"`
}

type LibraryVersionGroup struct {
	Id        string           `json:"id"`
	ProductId string           `json:"productId"`
	Name      string           `json:"name"`
	Icon      string           `json:"icon"`
	Versions  []LibraryVersion `json:"versions"`
}

type LibraryVersionsResult struct {
	Groups []LibraryVersionGroup `json:"groups"`
}

type FileExport struct {
	Url string `json:"url"`
}

type SelectionResult struct {
	Ids []string `json:"ids"`
}

// LibrarySelectionResult also says which selected files are ready, manageable,
// retryable, or represent multiple downloaded versions of an app.
type LibrarySelectionResult struct {
	Ids             []string `json:"ids"`
	ReadyIds        []string `json:"readyIds"`
	ManageIds       []string `json:"manageIds"`
	RetryIds        []string `json:"retryIds"`
	MultiVersionIds []string `json:"multiVersionIds"`
}

type SinfRightField struct {
	Tag      string `json:"tag"`
	ValueHex string `json:"valueHex"`
	ValueDec int64  `json:"valueDec"`
	Known    bool   `json:"known"`
}

type SinfDetails struct {
	Path          string               `json:"path"`
	Size          int                  `json:"size"`
	Format        string               `json:"format"`
	Scheme        string               `json:"scheme"`
	UserHex       string               `json:"userHex"`
	KeyId         int64                `json:"keyId"`
	IvivHex       string               `json:"ivivHex"`
	Name          string               `json:"name"`
	Righ          []SinfRightField     `json:"righ"`
	PrivSize      int                  `json:"privSize"`
	PrivSha256    string               `json:"privSha256"`
	SignSize      int                  `json:"signSize"`
	SignZero      bool                 `json:"signZero"`
	SignSha256    string               `json:"signSha256"`
	Synthetic     bool                 `json:"synthetic"`
	ItemMatch     *bool                `json:"itemMatch"`
	VendorMatch   *bool                `json:"vendorMatch"`
	KeyMatched    bool                 `json:"keyMatched"`
	PrivVerified  *bool                `json:"privVerified"`
	MachoVerify   FairPlayVerifyStatus `json:"machoVerify"`
	UserCurrent   bool                 `json:"userCurrent"`
	UserInKeyring bool                 `json:"userInKeyring"`
	UserLabel     string               `json:"userLabel"`
}

type CodeSignDetails struct {
	Status                 CodeSignStatus          `json:"status"`
	Integrity              CodeSignIntegrity       `json:"integrity"`
	Signature              PreflightSignature      `json:"signature"`
	Signer                 string                  `json:"signer"`
	Issuer                 string                  `json:"issuer"`
	TeamId                 string                  `json:"teamId"`
	Identifier             string                  `json:"identifier"`
	HasCodeResources       bool                    `json:"hasCodeResources"`
	HasProvisioningProfile bool                    `json:"hasProvisioningProfile"`
	ProfileType            ProvisioningProfileType `json:"profileType"`
	ProfileDeviceCount     int                     `json:"profileDeviceCount"`
	ProfileExpiresAt       string                  `json:"profileExpiresAt"`
	ProfileExpired         bool                    `json:"profileExpired"`
	CertExpiresAt          string                  `json:"certExpiresAt"`
	CertExpired            bool                    `json:"certExpired"`
	HasPreEncryptHashes    bool                    `json:"hasPreEncryptHashes"`
}

type FairPlayStatus struct {
	Encrypted                bool                   `json:"encrypted"`
	Sinf                     SinfPresence           `json:"sinf"`
	Recipe                   RecipeStatus           `json:"recipe"`
	CanUnbind                bool                   `json:"canUnbind"`
	CanBindCurrentAccount    bool                   `json:"canBindCurrentAccount"`
	CanBindAnyAccount        bool                   `json:"canBindAnyAccount"`
	Metadata                 MetadataPrivacy        `json:"metadata"`
	Privacy                  FilePrivacy            `json:"privacy"`
	AccountHint              string                 `json:"accountHint"`
	PortableManifest         PortableManifestStatus `json:"portableManifest"`
	PortableRecipeCount      int                    `json:"portableRecipeCount"`
	PortableVerify           FairPlayVerifyStatus   `json:"portableVerify"`
	ManifestSinfPaths        []string               `json:"manifestSinfPaths"`
	ManifestReplicationCount int                    `json:"manifestReplicationCount"`
}

type ExportRequest struct {
	Ids        []string   `json:"ids"`
	Filter     *Filter    `json:"filter"`
	Mode       ExportMode `json:"mode"`
	TargetDsid string     `json:"targetDsid"`
}

func (r ExportRequest) Selection() Selection {
	return Selection{Ids: r.Ids, Filter: r.Filter}
}

type LibraryDeleteRequest struct {
	Ids        []string `json:"ids"`
	Filter     *Filter  `json:"filter"`
	StopShares bool     `json:"stopShares,omitempty"`
}

func (r LibraryDeleteRequest) Selection() Selection {
	return Selection{Ids: r.Ids, Filter: r.Filter}
}

type PackageDetails struct {
	Id           string           `json:"id"`
	AppId        string           `json:"appId"`
	Source       PackageSource    `json:"source"`
	SourceStore  string           `json:"sourceStore"`
	ProductId    string           `json:"productId"`
	ProductName  string           `json:"productName"`
	ProductIcon  string           `json:"productIcon"`
	Country      string           `json:"country"`
	Categories   []StoreCategory          `json:"categories"`
	Tags         []StoreTag               `json:"tags"`
	BundleTags   []StoreTag               `json:"bundleTags,omitempty"`
	Description  storeindex.LocalizedText `json:"description,omitempty"`
	Name         string                   `json:"name"`
	CustomName   string                   `json:"customName"`
	Bundle       string                   `json:"bundle"`
	Developer    string                   `json:"developer"`
	DeveloperUrl string                   `json:"developerUrl"`
	Version      string                   `json:"version"`
	MinimumOs    string                   `json:"minimumOs"`
	ReleasedAt   string                   `json:"releasedAt"`
	Size         int64                    `json:"size"`
	CreatedAt    string                   `json:"createdAt"`
	CanManage    bool                     `json:"canManage"`
	CanRename    bool                     `json:"canRename"`
	Versions     []LibraryVersion         `json:"versions"`
	CodeSign     CodeSignDetails          `json:"codeSign"`
	FairPlay     FairPlayStatus           `json:"fairPlay"`
	Sinfs        []SinfDetails            `json:"sinfs"`
}

type RenamePackageRequest struct {
	Name string `json:"name"`
}
