package geo

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/oschwald/geoip2-golang"
)

type Location struct {
	Country string
	City    string
}

type Resolver struct {
	db       *geoip2.Reader
	endpoint string
	client   *http.Client
}

func New(databasePath, endpoint string) (*Resolver, error) {
	resolver := &Resolver{
		endpoint: endpoint,
		client:   &http.Client{Timeout: 4 * time.Second},
	}
	if databasePath != "" {
		db, err := geoip2.Open(databasePath)
		if err != nil {
			return nil, err
		}
		resolver.db = db
	}
	return resolver, nil
}

func (r *Resolver) Close() error {
	if r.db != nil {
		return r.db.Close()
	}
	return nil
}

func (r *Resolver) Lookup(ctx context.Context, ip string) Location {
	parsed := net.ParseIP(strings.TrimSpace(ip))
	if parsed == nil {
		return Location{}
	}
	if r.db != nil {
		record, err := r.db.City(parsed)
		if err == nil {
			city := record.City.Names["en"]
			country := record.Country.Names["en"]
			if country == "" {
				country = record.Country.IsoCode
			}
			return Location{Country: country, City: city}
		}
	}
	if r.endpoint == "" {
		return Location{}
	}

	endpoint := fmt.Sprintf(r.endpoint, url.PathEscape(parsed.String()))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Location{}
	}
	response, err := r.client.Do(req)
	if err != nil {
		return Location{}
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Location{}
	}
	var payload struct {
		Status  string `json:"status"`
		Country string `json:"country"`
		City    string `json:"city"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		return Location{}
	}
	if payload.Status != "success" {
		return Location{}
	}
	return Location{Country: payload.Country, City: payload.City}
}
