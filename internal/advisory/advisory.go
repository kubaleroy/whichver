// Package advisory reads OSV records and checks them against results.
package advisory

import (
	"context"
	"errors"
	"net/http"

	"github.com/kubaleroy/whichver/internal/model"
	"github.com/kubaleroy/whichver/internal/version"
)

// Advisory is one OSV record, reduced to one package.
type Advisory struct {
	ID        string
	Aliases   []string
	Summary   string
	Details   string
	URL       string
	Withdrawn string // RFC 3339 time, or ""
	Affected  []Range
	Versions  []string // versions the record lists one by one
}

// Range is one OSV range of type SEMVER or ECOSYSTEM.
type Range struct {
	Type   string
	Events []Event
}

// Event is one OSV range event; one field is set.
type Event struct {
	Introduced   string `json:"introduced,omitempty"`
	Fixed        string `json:"fixed,omitempty"`
	LastAffected string `json:"last_affected,omitempty"`
	Limit        string `json:"limit,omitempty"`
}

var errTODO = errors.New("not implemented")

// Fetch downloads the record id and keeps what it says about pkg.
func Fetch(ctx context.Context, client *http.Client, id, osvEcosystem, pkg string) (*Advisory, error) {
	return nil, errTODO
}

// Load parses a local OSV JSON record.
func Load(data []byte, osvEcosystem, pkg string) (*Advisory, error) { return nil, errTODO }

// LoadFile is Load for a file.
func LoadFile(path, osvEcosystem, pkg string) (*Advisory, error) { return nil, errTODO }

// Covers reports whether the advisory says v is affected.
func (a *Advisory) Covers(v string, sch version.Scheme) bool { return false }

// Ranges is the advisory's claim in GitHub advisory syntax.
func (a *Advisory) Ranges() []string { return nil }

// Compare checks the advisory against the results.
func Compare(a *Advisory, results []model.Result, sch version.Scheme) *model.Comparison {
	return &model.Comparison{}
}
