package wire

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/storeindex"
)

const (
	MaxSelectionSize  = 512
	MaxPageSize       = 1_024
	PublicMaxPageSize = 256
	MinSearchLength   = 2
	MaxFilenameBytes  = 512
	MaxMetadataLength = 256
	MaxBundleIdLength = 255
)

const (
	maxQueryLength         = 200
	maxLoginLength         = 320
	maxPasswordLength      = 1_024
	verificationCodeLength = 6
	maxVersionCursorLength = 1_024
	maxNameLength          = 100
	maxNumberLength        = 32
	maxDrmKeyImportBytes   = 65_536
	maxDrmKeyLabelRunes    = 128
	maxFilterValuesCount   = 64
)

// StoreSortKeys lists the sortable columns supported by the Store catalog.
var StoreSortKeys = []string{"name", "releasedAt", "size", "publishedAt"}

// MaxPageSizeFor returns the maximum page size enforced for the server visibility mode.
func MaxPageSizeFor(public bool) int {
	if public {
		return PublicMaxPageSize
	}
	return MaxPageSize
}

// Store validation predicates delegated to storeindex so API handlers stay decoupled from codec internals.
func ValidCategoryId(value string) bool { return storeindex.ValidCategoryId(value) }
func ValidProductId(value string) bool  { return storeindex.ValidProductId(value) }
func ValidTagId(value string) bool      { return storeindex.ValidTagId(value) }
func ValidCountryCode(value string) bool {
	return storeindex.ValidCountryCode(value)
}
func ValidIconName(value string) bool { return storeindex.ValidIconName(value) }
func ValidCdHash(value string) bool   { return storeindex.ValidCdHash(value) }

func validIdList(ids []string, max int, check func(string) bool) bool {
	if len(ids) > max {
		return false
	}
	for _, id := range ids {
		if !check(id) {
			return false
		}
	}
	return true
}

// Text reports whether value is valid UTF-8 of at most max bytes without control characters.
func Text(value string, max int) bool {
	return len(value) <= max && utf8.ValidString(value) && !strings.ContainsFunc(value, unicode.IsControl)
}

// MultilineText reports whether value is valid UTF-8 of at most max bytes without control characters other than LF/CR/TAB.
func MultilineText(value string, max int) bool {
	return len(value) <= max && utf8.ValidString(value) && !strings.ContainsFunc(value, func(r rune) bool {
		return r != '\n' && r != '\r' && r != '\t' && unicode.IsControl(r)
	})
}

// Search reports whether a query is empty or long enough for the search index.
func Search(value string) bool {
	return Text(value, maxQueryLength) && (value == "" || utf8.RuneCountInString(value) >= MinSearchLength)
}

// Uuid reports whether value is a UUID in its canonical form.
func Uuid(value string) bool {
	parsed, err := uuid.Parse(value)
	return err == nil && parsed.String() == value
}

// Number reports whether value is a positive decimal integer such as an App Store or version ID.
func Number(value string) bool {
	return value != "" && len(value) <= maxNumberLength && strings.Trim(value, "0123456789") == "" && strings.TrimLeft(value, "0") != ""
}

func numbers(ids []string) bool {
	return !slices.ContainsFunc(ids, func(id string) bool { return !Number(id) })
}

func invalid(ok bool) error {
	if ok {
		return nil
	}
	return fault.InvalidRequest
}

func distinctUuids(ids []string) bool {
	if len(ids) > MaxSelectionSize {
		return false
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !Uuid(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

// Validate accepts either explicit ids or a filter, never both. Ids are
// checked by the list they name: see For.
func (s Selection) Validate() error {
	if (s.Filter == nil) == (len(s.Ids) == 0) || len(s.Ids) > MaxSelectionSize || s.Filter != nil && !Search(s.Filter.Query) {
		return fault.InvalidRequest
	}
	return nil
}

func validBundleId(value string) bool {
	return value != "" && Text(value, MaxBundleIdLength) && !strings.ContainsFunc(value, unicode.IsSpace)
}

func validStoreItemId(value string) bool {
	if prodId, ok := strings.CutPrefix(value, "product:"); ok {
		return storeindex.ValidProductId(prodId)
	}
	return validBundleId(value)
}

func distinctStoreItemIds(ids []string) bool {
	if len(ids) > MaxSelectionSize {
		return false
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !validStoreItemId(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func validStoreFilter(f *Filter) bool {
	if f == nil {
		return true
	}
	return validIdList(f.Countries, maxFilterValuesCount, func(c string) bool { return c == "none" || storeindex.ValidCountryCode(c) }) &&
		validIdList(f.Categories, maxFilterValuesCount, storeindex.ValidCategoryId) &&
		validIdList(f.Tags, maxFilterValuesCount, storeindex.ValidTagId)
}

// For checks a selection of a table's rows: catalog apps by App Store id,
// store items by product:<uuid> or bundle id, library files and shares by UUID, each list with only its own filter.
func (s Selection) For(table Table) error {
	if err := s.Validate(); err != nil {
		return err
	}
	if f := s.Filter; f != nil {
		hasStoreFilters := len(f.Countries) > 0 || len(f.Categories) > 0 || len(f.Tags) > 0
		if f.Delisted && table != CatalogTable || f.Mine && table != LibraryTable || hasStoreFilters && table != StoreTable {
			return fault.InvalidRequest
		}
		if table == StoreTable && !validStoreFilter(f) {
			return fault.InvalidRequest
		}
	}
	switch table {
	case CatalogTable:
		return invalid(numbers(s.Ids))
	case StoreTable:
		return invalid(distinctStoreItemIds(s.Ids))
	default:
		return invalid(distinctUuids(s.Ids))
	}
}

func (r DownloadRequest) Validate() error {
	if err := r.Selection.For(CatalogTable); err != nil {
		return err
	}
	if len(r.Versions) > MaxSelectionSize || r.Selection.Filter != nil && len(r.Versions) > 0 {
		return fault.InvalidRequest
	}
	return invalid(!slices.ContainsFunc(r.Versions, func(v DownloadVersion) bool { return !Number(v.AppId) || !Number(v.VersionId) }))
}

func validateCredentials(email, password, code string) error {
	if !Text(email, maxLoginLength) || !Text(password, maxPasswordLength) {
		return fault.InvalidCredentials
	}
	if code != "" && (len(code) != verificationCodeLength || strings.Trim(code, "0123456789") != "") {
		return fault.InvalidCredentials
	}
	return nil
}

func (r LoginRequest) Validate() error {
	return validateCredentials(r.Email, r.Password, r.Code)
}

func (r VersionPageRequest) Validate() error {
	return invalid(r.Limit >= 0 && r.Limit <= MaxPageSize && Text(r.Cursor, maxVersionCursorLength) &&
		(r.Revision == "" || Uuid(r.Revision)) && (r.Move == "" || r.Move == "next" || r.Move == "prev"))
}

func (p PreferencesInput) Validate() error {
	return invalid(slices.Contains(Languages, p.Language) && slices.Contains(Themes, p.Theme))
}

func order(sort string, direction Direction) error {
	return invalid(Text(sort, maxNameLength) && sort != "" && slices.Contains(Directions, direction))
}

func (v CatalogView) Validate() error { return order(v.Sort, v.Direction) }

func (v StoreView) Validate() error { return order(v.Sort, v.Direction) }

func (v LibraryView) Validate() error { return order(v.Sort, v.Direction) }

func (v ShareView) Validate() error { return order(v.Sort, v.Direction) }

func (d DeviceSettings) Validate() error {
	ok := Text(d.Model, maxNameLength) && Text(d.OsVersion, maxNameLength) &&
		Text(d.Locale, maxNameLength) && Text(d.TimeZone, maxNameLength)
	if !ok {
		return fault.InvalidDeviceSettings
	}
	return nil
}

func (r DebugExportRequest) Validate() error {
	if len(r.Ids) == 0 || len(r.Ids) > MaxSelectionSize {
		return fault.InvalidRequest
	}
	seen := make(map[int64]bool, len(r.Ids))
	for _, id := range r.Ids {
		if id <= 0 || seen[id] {
			return fault.InvalidRequest
		}
		seen[id] = true
	}
	return nil
}

func (r DrmKeyImportRequest) Validate() error {
	trimmed := strings.TrimSpace(r.Data)
	if trimmed == "" || len(trimmed) > maxDrmKeyImportBytes || !utf8.ValidString(trimmed) {
		return fault.InvalidDrmKey
	}
	label := strings.TrimSpace(r.Label)
	if !utf8.ValidString(label) || utf8.RuneCountInString(label) > maxDrmKeyLabelRunes || strings.ContainsFunc(label, unicode.IsControl) {
		return fault.InvalidDrmKey
	}
	return nil
}

func (r OneTimeDrmLoginRequest) Validate() error {
	return validateCredentials(r.Email, r.Password, r.Code)
}

func (r ShareRequest) Validate() error {
	if err := r.Selection().For(LibraryTable); err != nil {
		return err
	}
	return invalid(r.TargetDsid == "" || Number(r.TargetDsid))
}

func (r ExportRequest) Validate() error {
	if err := r.Selection().For(LibraryTable); err != nil {
		return err
	}
	if r.Mode != "" && !slices.Contains(ExportModes, r.Mode) {
		return fault.InvalidRequest
	}
	return invalid(r.TargetDsid == "" || Number(r.TargetDsid))
}

func (r LibraryDeleteRequest) Validate() error {
	return r.Selection().For(LibraryTable)
}

func (r LibraryVersionsRequest) Validate() error {
	if len(r.Ids) == 0 {
		return fault.InvalidSelection
	}
	if len(r.Ids) > MaxSelectionSize {
		return fault.SelectionTooLarge
	}
	return invalid(distinctUuids(r.Ids))
}

func (r RenamePackageRequest) Validate() error {
	return invalid(Text(strings.TrimSpace(r.Name), MaxMetadataLength))
}
