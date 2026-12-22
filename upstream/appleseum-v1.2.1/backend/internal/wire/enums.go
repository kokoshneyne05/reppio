package wire

const (
	Queued      DownloadStatus = "queued"
	Downloading DownloadStatus = "downloading"
	Preparing   DownloadStatus = "preparing"
	Canceling   DownloadStatus = "canceling"
	Done        DownloadStatus = "done"
	Failed      DownloadStatus = "failed"
	Canceled    DownloadStatus = "canceled"
)

const (
	CatalogIdle    CatalogStatus = "idle"
	CatalogLoading CatalogStatus = "loading"
	CatalogReady   CatalogStatus = "ready"
	CatalogFailed  CatalogStatus = "failed"
)

const (
	English Language = "en"
	Russian Language = "ru"
)

const (
	Light Theme = "light"
	Dark  Theme = "dark"
)

const (
	CatalogTable Table = "catalog"
	StoreTable   Table = "store"
	LibraryTable Table = "library"
	SharesTable  Table = "shares"
)

const (
	Ascending  Direction = "asc"
	Descending Direction = "desc"
)

const (
	AuthReady    AuthState = "ready"
	AuthPassword AuthState = "password"
	AuthCode     AuthState = "code"
)

const (
	InstallWaiting      InstallationStage = "waiting"
	InstallManifest     InstallationStage = "manifest"
	InstallWaitingIpa   InstallationStage = "waitingIpa"
	InstallTransferring InstallationStage = "transferring"
	InstallInterrupted  InstallationStage = "interrupted"
	InstallFailed       InstallationStage = "failed"
	InstallComplete     InstallationStage = "complete"
)

const (
	CodeSignAppleAppStore  CodeSignStatus = "apple_app_store"
	CodeSignAppleDeveloper CodeSignStatus = "apple_developer"
	CodeSignSelfSigned     CodeSignStatus = "self_signed"
	CodeSignInvalid        CodeSignStatus = "invalid"
	CodeSignUnsigned       CodeSignStatus = "unsigned"
)

const (
	CodeSignIntegrityNone               CodeSignIntegrity = ""
	CodeSignIntegrityValid              CodeSignIntegrity = "valid"
	CodeSignIntegrityExecutableMismatch CodeSignIntegrity = "executable_mismatch"
	CodeSignIntegrityMetadataMismatch   CodeSignIntegrity = "metadata_mismatch"
	CodeSignIntegrityMismatch           CodeSignIntegrity = "mismatch"
)

const (
	FairPlayVerifyNone               FairPlayVerifyStatus = ""
	FairPlayVerifyVerified           FairPlayVerifyStatus = "verified"
	FairPlayVerifyMismatch           FairPlayVerifyStatus = "mismatch"
	FairPlayVerifyUnverifiableLegacy FairPlayVerifyStatus = "unverifiable_legacy"
	FairPlayVerifyUnavailable        FairPlayVerifyStatus = "unavailable"
)

const (
	SinfBound     SinfPresence = "bound"
	SinfSynthetic SinfPresence = "synthetic"
	SinfAbsent    SinfPresence = "absent"
)

const (
	RecipeReady  RecipeStatus = "ready"
	RecipeAbsent RecipeStatus = "absent"
)

const (
	MetadataAbsent  MetadataPrivacy = "absent"
	MetadataCatalog MetadataPrivacy = "catalog"
	MetadataAccount MetadataPrivacy = "account"
)

const (
	PortableAbsent  PortableManifestStatus = "absent"
	PortableValid   PortableManifestStatus = "valid"
	PortableInvalid PortableManifestStatus = "invalid"
)

const (
	DrmAbsent       DrmKeyStatus = "absent"
	DrmPending      DrmKeyStatus = "pending"
	DrmReady        DrmKeyStatus = "ready"
	DrmFailed       DrmKeyStatus = "failed"
	DrmLimitReached DrmKeyStatus = "limit_reached"
)

const (
	DrmSourceAuto     DrmKeySource = "auto"
	DrmSourceImported DrmKeySource = "imported"
	DrmSourceOneTime  DrmKeySource = "one_time"
)

const (
	FilePrivacyClean       FilePrivacy = "clean"
	FilePrivacySinfTraces  FilePrivacy = "sinf_traces"
	FilePrivacyAccountData FilePrivacy = "account_data"
)

const (
	PreflightOpen           PreflightFairPlay = "open"
	PreflightPortable       PreflightFairPlay = "portable"
	PreflightBound          PreflightFairPlay = "bound"
	PreflightMissingLicense PreflightFairPlay = "missing_license"
)

const (
	PreflightSignatureOk      PreflightSignature = "ok"
	PreflightSignatureWarning PreflightSignature = "warning"
	PreflightSignatureInvalid PreflightSignature = "invalid"
)

const (
	ProfileNone           ProvisioningProfileType = ""
	ProfileEnterprise     ProvisioningProfileType = "enterprise"
	ProfileAdHoc          ProvisioningProfileType = "ad_hoc"
	ProfileDevelopment    ProvisioningProfileType = "development"
	ProfileAppStoreUpload ProvisioningProfileType = "app_store_upload"
	ProfileTestFlight     ProvisioningProfileType = "testflight"
	ProfileUnknown        ProvisioningProfileType = "unknown"
)

const (
	ExportPortable ExportMode = "portable"
	ExportAccount  ExportMode = "account"
)

const (
	PackageSourceAppStore PackageSource = "appstore"
	PackageSourceStore    PackageSource = "store"
	PackageSourceImport   PackageSource = "import"
)

// DownloadStatus is the state of one transfer; the schema's CHECK lists the same values.
type DownloadStatus string

var DownloadStatuses = []DownloadStatus{Queued, Downloading, Preparing, Canceling, Done, Failed, Canceled}

// CatalogStatus is the state of the account's purchase list refresh.
type CatalogStatus string

var CatalogStatuses = []CatalogStatus{CatalogIdle, CatalogLoading, CatalogReady, CatalogFailed}

type Language string

var Languages = []Language{English, Russian}

type Theme string

var Themes = []Theme{Light, Dark}

// Table names a list whose sorting and filters are saved per browser session.
type Table string

var TableNames = []Table{CatalogTable, StoreTable, LibraryTable, SharesTable}

type Direction string

var Directions = []Direction{Ascending, Descending}

// AuthState is what signing in waits for: nothing, the password again, or a verification code.
type AuthState string

var AuthStates = []AuthState{AuthReady, AuthPassword, AuthCode}

// InstallationStage is how far the server has seen one installation attempt
// get: nothing yet, the manifest, the IPA files, or the end of their delivery.
// An interrupted transfer may still resume; a failed manifest ends the attempt.
type InstallationStage string

var InstallationStages = []InstallationStage{InstallWaiting, InstallManifest, InstallWaitingIpa, InstallTransferring, InstallInterrupted, InstallFailed, InstallComplete}

type CodeSignStatus string

var CodeSignStatuses = []CodeSignStatus{CodeSignAppleAppStore, CodeSignAppleDeveloper, CodeSignSelfSigned, CodeSignInvalid, CodeSignUnsigned}

type CodeSignIntegrity string

var CodeSignIntegrities = []CodeSignIntegrity{CodeSignIntegrityNone, CodeSignIntegrityValid, CodeSignIntegrityExecutableMismatch, CodeSignIntegrityMetadataMismatch, CodeSignIntegrityMismatch}

type FairPlayVerifyStatus string

var FairPlayVerifyStatuses = []FairPlayVerifyStatus{FairPlayVerifyNone, FairPlayVerifyVerified, FairPlayVerifyMismatch, FairPlayVerifyUnverifiableLegacy, FairPlayVerifyUnavailable}

type SinfPresence string

var SinfPresences = []SinfPresence{SinfBound, SinfSynthetic, SinfAbsent}

type RecipeStatus string

var RecipeStatuses = []RecipeStatus{RecipeReady, RecipeAbsent}

type MetadataPrivacy string

var MetadataPrivacies = []MetadataPrivacy{MetadataAbsent, MetadataCatalog, MetadataAccount}

type PortableManifestStatus string

var PortableManifestStatuses = []PortableManifestStatus{PortableAbsent, PortableValid, PortableInvalid}

type DrmKeyStatus string

var DrmKeyStatuses = []DrmKeyStatus{DrmAbsent, DrmPending, DrmReady, DrmFailed, DrmLimitReached}

type DrmKeySource string

var DrmKeySources = []DrmKeySource{DrmSourceAuto, DrmSourceImported, DrmSourceOneTime}

type FilePrivacy string

var FilePrivacies = []FilePrivacy{FilePrivacyClean, FilePrivacySinfTraces, FilePrivacyAccountData}

type PreflightFairPlay string

var PreflightFairPlays = []PreflightFairPlay{PreflightOpen, PreflightPortable, PreflightBound, PreflightMissingLicense}

type PreflightSignature string

var PreflightSignatures = []PreflightSignature{PreflightSignatureOk, PreflightSignatureWarning, PreflightSignatureInvalid}

type ProvisioningProfileType string

var ProvisioningProfileTypes = []ProvisioningProfileType{ProfileNone, ProfileEnterprise, ProfileAdHoc, ProfileDevelopment, ProfileAppStoreUpload, ProfileTestFlight, ProfileUnknown}

type ExportMode string

var ExportModes = []ExportMode{ExportPortable, ExportAccount}

type PackageSource string

var PackageSources = []PackageSource{PackageSourceAppStore, PackageSourceStore, PackageSourceImport}
