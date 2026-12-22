package wire

type DrmKeySummary struct {
	Dsid      string       `json:"dsid"`
	Label     string       `json:"label"`
	UserHex   string       `json:"userHex"`
	KeyIds    []int64      `json:"keyIds"`
	Source    DrmKeySource `json:"source"`
	Current   bool         `json:"current"`
	UpdatedAt string       `json:"updatedAt"`
}

type DrmKeyList struct {
	Items []DrmKeySummary `json:"items"`
}

type DrmKeyImportRequest struct {
	Data  string `json:"data"`
	Label string `json:"label"`
}

type DrmKeyExport struct {
	Token    string `json:"token"`
	Json     string `json:"json"`
	Filename string `json:"filename"`
}

type OneTimeDrmLoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Code     string `json:"code"`
}
