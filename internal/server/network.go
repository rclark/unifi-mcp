package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rclark/unifi-mcp/internal/unifi"
)

// siteResolver maps site IDs, internal references and names to Network site IDs.
type siteResolver struct {
	c           *unifi.Client
	defaultSite string

	mu        sync.Mutex
	sites     []siteInfo
	sitesTime time.Time
}

type siteInfo struct {
	ID                string `json:"id"`
	InternalReference string `json:"internalReference"`
	Name              string `json:"name"`
}

type page[T any] struct {
	Offset     int `json:"offset"`
	Limit      int `json:"limit"`
	Count      int `json:"count"`
	TotalCount int `json:"totalCount"`
	Data       []T `json:"data"`
}

const siteCacheTTL = 5 * time.Minute

var uuidRE = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// resolveSite maps a site ID, internal reference or name to a site ID. An empty
// site resolves to the default site or the console's only site.
func (n *siteResolver) resolveSite(ctx context.Context, site string) (string, error) {
	site = strings.TrimSpace(site)
	if site == "" {
		site = n.defaultSite
	}
	if uuidRE.MatchString(site) {
		return site, nil
	}
	sites, err := n.listSites(ctx)
	if err != nil {
		return "", fmt.Errorf("resolving site: %w", err)
	}
	if site == "" {
		switch len(sites) {
		case 1:
			return sites[0].ID, nil
		case 0:
			return "", fmt.Errorf("no sites found on this console")
		default:
			return "", fmt.Errorf("this console has %d sites; pass site (one of: %s)", len(sites), describeSites(sites))
		}
	}
	for _, st := range sites {
		if strings.EqualFold(st.ID, site) || strings.EqualFold(st.InternalReference, site) || strings.EqualFold(st.Name, site) {
			return st.ID, nil
		}
	}
	return "", fmt.Errorf("site %q not found (available: %s)", site, describeSites(sites))
}

func (n *siteResolver) listSites(ctx context.Context) ([]siteInfo, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.sites != nil && time.Since(n.sitesTime) < siteCacheTTL {
		return n.sites, nil
	}
	var all []siteInfo
	const pageSize = 200
	for offset := 0; offset < 10*pageSize; offset += pageSize {
		q := url.Values{"offset": {strconv.Itoa(offset)}, "limit": {strconv.Itoa(pageSize)}}
		raw, err := n.c.Do(ctx, http.MethodGet, "/v1/sites", q, nil)
		if err != nil {
			return nil, err
		}
		var p page[siteInfo]
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("decoding sites: %w", err)
		}
		all = append(all, p.Data...)
		if len(p.Data) == 0 || len(all) >= p.TotalCount {
			break
		}
	}
	n.sites, n.sitesTime = all, time.Now()
	return all, nil
}

func describeSites(sites []siteInfo) string {
	parts := make([]string, 0, len(sites))
	for _, s := range sites {
		label := s.Name
		if s.InternalReference != "" && !strings.EqualFold(s.InternalReference, s.Name) {
			label += " [" + s.InternalReference + "]"
		}
		parts = append(parts, fmt.Sprintf("%s (%s)", label, s.ID))
	}
	return strings.Join(parts, ", ")
}
