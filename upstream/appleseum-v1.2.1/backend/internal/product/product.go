package product

const (
	Name            = "appleseum"
	DisplayName     = "Appleseum"
	Tagline         = "The apps you need are here"
	TaglineRu       = "Нужные приложения здесь"
	RepositoryUrl   = "https://github.com/hyperion-cs/appleseum"
	DefHttpPort     = "8080"
	DefManifestPort = "8443"
)

// Release builds override Version and Commit with -ldflags -X.
var (
	Version = "0.0.0"
	Commit  = ""
)

// ReleaseVersion returns "v<Version>" or "v<Version> (<Commit>)" when Commit is set.
func ReleaseVersion() string {
	if Commit == "" {
		return "v" + Version
	}
	return "v" + Version + " (" + Commit + ")"
}
