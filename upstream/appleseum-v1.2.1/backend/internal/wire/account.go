package wire

import "appleseum/backend/internal/fault"

type Account struct {
	Email      string `json:"email"`
	Name       string `json:"name"`
	Id         string `json:"id"`
	Country    string `json:"country"`
	Storefront string `json:"storefront"`
	// SignedInAt is when Apple last accepted the password, or "" when unknown.
	SignedInAt string `json:"signedInAt"`
}

type LoginRequest struct {
	Remember bool   `json:"remember"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Code     string `json:"code"`
}

// DeviceSettings: the interface picks one locale; Apple receives its language, locale and region.
type DeviceSettings struct {
	Model     string `json:"model"`
	OsVersion string `json:"osVersion"`
	Locale    string `json:"locale"`
	TimeZone  string `json:"timeZone"`
}

// DeviceProfile is the settings screen: the device's identifiers, its settings and what they may be.
type DeviceProfile struct {
	ReadOnly      bool           `json:"readOnly"`
	Models        []DeviceModel  `json:"models"`
	OsVersions    []MacOsVersion `json:"osVersions"`
	Settings      DeviceSettings `json:"settings"`
	Id            string         `json:"id"`
	Guid          string         `json:"guid"`
	MachineName   string         `json:"machineName"`
	ClientVersion string         `json:"clientVersion"`
}

// DeviceModel is a Mac model and the major macOS versions it runs.
type DeviceModel struct {
	Id    string `json:"id"`
	Name  string `json:"name"`
	MinOs int    `json:"minOs"`
	MaxOs int    `json:"maxOs"`
}

type MacOsVersion struct {
	Version string `json:"version"`
}

// DrmAccountStatus reports the current account's FairPlay DRM key readiness.
type DrmAccountStatus struct {
	Status    DrmKeyStatus `json:"status"`
	Error     fault.Code   `json:"error"`
	UserHex   string       `json:"userHex"`
	KeyIds    []int64      `json:"keyIds"`
	UpdatedAt string       `json:"updatedAt"`
}

type ProfileSummary struct {
	CatalogApps   int64            `json:"catalogApps"`
	DelistedApps  int64            `json:"delistedApps"`
	SignedInAt    string           `json:"signedInAt"`
	PasswordSaved bool             `json:"passwordSaved"`
	Drm           DrmAccountStatus `json:"drm"`
}
