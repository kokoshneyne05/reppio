package wire

type ShareItem struct {
	Id         string `json:"id"`
	Name       string `json:"name"`
	Icon       string `json:"icon"`
	ProductId  string `json:"productId"`
	BundleName string `json:"bundleName"`
	BundleIcon string `json:"bundleIcon"`
	Version    string `json:"version"`
	MinimumOs  string `json:"minimumOs"`
	ReleasedAt string `json:"releasedAt"`
}

type Share struct {
	Cursor        string      `json:"cursor"`
	Owner         string      `json:"owner"`
	TargetAccount string      `json:"targetAccount"`
	CreatedAt     string      `json:"createdAt"`
	Name          string      `json:"name"`
	Icon          string      `json:"icon"`
	Id            string      `json:"id"`
	Url           string      `json:"url"`
	QrUrl         string      `json:"qrUrl,omitempty"`
	Count         int         `json:"count"`
	Items         []ShareItem `json:"items"`
}

type SharePage = Page[Share]

type ShareRequest struct {
	Ids        []string `json:"ids"`
	Filter     *Filter  `json:"filter"`
	TargetDsid string   `json:"targetDsid"`
}

func (r ShareRequest) Selection() Selection {
	return Selection{Ids: r.Ids, Filter: r.Filter}
}

type SharePreflightItem struct {
	Id                     string                  `json:"id"`
	Name                   string                  `json:"name"`
	Icon                   string                  `json:"icon"`
	ProductId              string                  `json:"productId"`
	BundleName             string                  `json:"bundleName"`
	CanManage              bool                    `json:"canManage"`
	FairPlay               PreflightFairPlay       `json:"fairPlay"`
	SinfUserHex            string                  `json:"sinfUserHex"`
	AccountHint            string                  `json:"accountHint"`
	CanUnbind              bool                    `json:"canUnbind"`
	Signature              PreflightSignature      `json:"signature"`
	CodeSignStatus         CodeSignStatus          `json:"codeSignStatus"`
	CodeSignIntegrity      CodeSignIntegrity       `json:"codeSignIntegrity"`
	HasProvisioningProfile bool                    `json:"hasProvisioningProfile"`
	ProfileType            ProvisioningProfileType `json:"profileType"`
	ProfileDeviceCount     int                     `json:"profileDeviceCount"`
	ProfileExpired         bool                    `json:"profileExpired"`
	CertExpired            bool                    `json:"certExpired"`
}

type SharePreflight struct {
	Items                 []SharePreflightItem `json:"items"`
	Keys                  []DrmKeySummary      `json:"keys"`
	CurrentAccountUserHex string               `json:"currentAccountUserHex"`
}

// InstallationProgress reports delivery observed by the server, not iOS installation.
// Percent weighs every package of the share by its size.
type InstallationProgress struct {
	Stage   InstallationStage `json:"stage"`
	Percent int               `json:"percent"`
	// Skipped counts the share's apps the device never requested once delivery
	// is complete; iOS does not download an app that is already installed.
	Skipped int `json:"skipped"`
}
