package advisory

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Variables, so that tests can point them at a local server.
var (
	apiURL    = "https://api.osv.dev/v1/vulns/"
	bucketURL = "https://osv-vulnerabilities.storage.googleapis.com/"
	// apiTimeout leaves time for the bucket when the API does not answer.
	apiTimeout = 15 * time.Second
)

// bucketDirs also is the list of ecosystems Fetch accepts: the name becomes a
// part of a URL.
var bucketDirs = map[string]bool{"npm": true, "PyPI": true, "crates.io": true, "RubyGems": true, "Packagist": true, "Go": true}

var (
	ghsaRe = regexp.MustCompile(`^GHSA(-[23456789cfghjmpqrvwx]{4}){3}$`)
	idRe   = regexp.MustCompile(`^(CVE|PYSEC|MAL|GO|RUSTSEC|OSV|RSEC|DRUPAL-(CONTRIB|CORE)|EEF-CVE)-[0-9]{4}-[0-9]{1,12}$`)
)

var errMissing = errors.New("no such record")

// checkID validates an advisory id and returns its canonical spelling.
func checkID(id string) (string, error) {
	id = strings.ToUpper(strings.TrimSpace(id))
	if rest, ok := strings.CutPrefix(id, "GHSA"); ok {
		id = "GHSA" + strings.ToLower(rest)
	}
	if !ghsaRe.MatchString(id) && !idRe.MatchString(id) {
		return "", fmt.Errorf("%.60q is not an advisory id; expected one like GHSA-35jh-r3h4-6jhm, CVE-2021-23337 or PYSEC-2021-66", id)
	}
	return id, nil
}

// Fetch downloads the record id and keeps what it says about pkg. It asks the
// OSV API first, then the public OSV bucket.
//
// CVE records often name no packages, so for a CVE id Fetch follows the aliases
// to a record that does. The bucket files such advisories under the GHSA id
// only, so without the API a CVE id cannot be found.
func Fetch(ctx context.Context, client *http.Client, id, osvEcosystem, pkg string) (*Advisory, error) {
	id, err := checkID(id)
	if err != nil {
		return nil, err
	}
	if !bucketDirs[osvEcosystem] {
		return nil, fmt.Errorf("OSV has no ecosystem %q", osvEcosystem)
	}
	if client == nil {
		client = http.DefaultClient
	}
	rec, err := fetchRecord(ctx, client, id, osvEcosystem)
	if err != nil {
		return nil, err
	}
	a, err := rec.reduce(osvEcosystem, pkg)
	if !errors.Is(err, errNotListed) || !strings.HasPrefix(id, "CVE-") {
		return a, err
	}
	tried := 0
	for _, alias := range rec.Aliases {
		alias, bad := checkID(alias)
		if bad != nil || strings.HasPrefix(alias, "CVE-") {
			continue
		}
		if tried++; tried > 5 {
			break
		}
		other, ferr := fetchRecord(ctx, client, alias, osvEcosystem)
		if ferr != nil {
			if ctx.Err() != nil {
				return nil, ferr
			}
			continue
		}
		if b, rerr := other.reduce(osvEcosystem, pkg); rerr == nil {
			return b, nil
		}
	}
	return nil, err
}

func fetchRecord(ctx context.Context, client *http.Client, id, ecosystem string) (*record, error) {
	apiCtx, cancel := context.WithTimeout(ctx, apiTimeout)
	rec, apiErr := get(apiCtx, client, apiURL+id, id)
	cancel()
	if apiErr == nil {
		return rec, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	rec, err := get(ctx, client, bucketURL+ecosystem+"/"+id+".json", id)
	switch {
	case err == nil:
		return rec, nil
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case !errors.Is(err, errMissing):
		return nil, fmt.Errorf("cannot fetch %s: OSV API: %v; OSV bucket: %w", id, apiErr, err)
	case errors.Is(apiErr, errMissing):
		return nil, fmt.Errorf("OSV has no advisory %s", id)
	case strings.HasPrefix(id, "CVE-"):
		return nil, fmt.Errorf("cannot look up %s: the OSV API is not reachable (%v), and the OSV download bucket files advisories under their GHSA id; use the GHSA id instead (search https://github.com/advisories?query=%s)", id, apiErr, id)
	}
	return nil, fmt.Errorf("the OSV bucket has no %s for %s, and the OSV API is not reachable (%v)", id, ecosystem, apiErr)
}

func get(ctx context.Context, client *http.Client, url, id string) (*record, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, errMissing
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP status %d", resp.StatusCode)
	}
	data, err := readRecord(resp.Body)
	if err != nil {
		return nil, err
	}
	rec, err := parse(data)
	if err != nil {
		return nil, err
	}
	if got, err := checkID(rec.ID); err != nil || got != id {
		return nil, fmt.Errorf("asked for %s, got the record %.60q", id, rec.ID)
	}
	return rec, nil
}
