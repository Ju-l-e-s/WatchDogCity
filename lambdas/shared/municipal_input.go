package shared

import (
	"net/url"
	"os"
	"path"
	"strings"
)

// An empty scope leaves provider processing disabled. "*" is an explicit
// authorization for the normal municipal intake after the pilot.
func DocumentScopeAllows(councilID string) bool {
	scope := os.Getenv("DOCUMENT_API_COUNCIL")
	return councilID != "" && (scope == "*" || (scope != "" && scope == councilID))
}

func MunicipalPDFURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host == "www.mairie-begles.fr" &&
		u.User == nil && !u.ForceQuery && u.RawQuery == "" && u.Fragment == "" &&
		u.RawPath == "" && path.Clean(u.Path) == u.Path &&
		strings.HasPrefix(u.Path, "/app/uploads/") && strings.HasSuffix(strings.ToLower(u.Path), ".pdf")
}
