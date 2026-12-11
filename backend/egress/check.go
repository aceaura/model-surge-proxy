package egress

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
	"github.com/aceaura/model-surge-proxy/backend/kernel/engine"
	"github.com/aceaura/model-surge-proxy/backend/probe"
)

// GeoInfo is the egress's public IP geolocation as reported by ip-api.com.
type GeoInfo struct {
	OK          bool    `json:"ok"`
	IP          string  `json:"ip,omitempty"`
	Country     string  `json:"country,omitempty"`
	CountryCode string  `json:"country_code,omitempty"`
	ISP         string  `json:"isp,omitempty"`
	Org         string  `json:"org,omitempty"`
	AS          string  `json:"as,omitempty"`
	Location    string  `json:"location,omitempty"`
	Timezone    string  `json:"timezone,omitempty"`
	Lat         float64 `json:"lat"`
	Lon         float64 `json:"lon"`
	Error       string  `json:"error,omitempty"`
}

const geoEndpoint = "http://ip-api.com/json/?fields=status,message,country,countryCode,city,regionName,lat,lon,timezone,isp,org,as,query"

// CheckTarget validates and performs a bounded website/speed download through
// one egress. Any http(s) destination is allowed on purpose: the admin tests
// arbitrary sites through their own configured proxy, not from the server.
func (s *Service) CheckTarget(ctx context.Context, id, target string, maxBytes int64) (probe.FetchResult, error) {
	value, err := s.checkableEgress(ctx, id)
	if err != nil {
		return probe.FetchResult{}, err
	}
	parsed, err := url.Parse(target)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return probe.FetchResult{}, apperr.New(apperr.InvalidRequest, "url: 必须是有效的 http 或 https URL")
	}
	if maxBytes <= 0 || maxBytes > 64<<20 {
		return probe.FetchResult{}, apperr.New(apperr.InvalidRequest, "max_bytes: 超出允许范围（1..67108864）")
	}
	return probe.Fetch(ctx, s.listenAddress(value), value.Username, value.Password, target, maxBytes), nil
}

// CheckGeo resolves the egress's public IP geolocation through the egress.
func (s *Service) CheckGeo(ctx context.Context, id string) (GeoInfo, error) {
	value, err := s.checkableEgress(ctx, id)
	if err != nil {
		return GeoInfo{}, err
	}
	body, fetched := probe.FetchBody(ctx, s.listenAddress(value), value.Username, value.Password, geoEndpoint, 64<<10)
	if !fetched.OK {
		return GeoInfo{Error: fetched.Error}, nil
	}
	var payload struct {
		Status      string  `json:"status"`
		Message     string  `json:"message"`
		Country     string  `json:"country"`
		CountryCode string  `json:"countryCode"`
		City        string  `json:"city"`
		RegionName  string  `json:"regionName"`
		Lat         float64 `json:"lat"`
		Lon         float64 `json:"lon"`
		Timezone    string  `json:"timezone"`
		ISP         string  `json:"isp"`
		Org         string  `json:"org"`
		AS          string  `json:"as"`
		Query       string  `json:"query"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return GeoInfo{Error: "geolocation response is not valid JSON"}, nil
	}
	if payload.Status != "success" {
		return GeoInfo{Error: "geolocation lookup failed: " + payload.Message}, nil
	}
	location := payload.City
	if payload.RegionName != "" && payload.RegionName != payload.City {
		if location != "" {
			location += ", "
		}
		location += payload.RegionName
	}
	return GeoInfo{
		OK:          true,
		IP:          payload.Query,
		Country:     payload.Country,
		CountryCode: payload.CountryCode,
		ISP:         payload.ISP,
		Org:         payload.Org,
		AS:          payload.AS,
		Location:    location,
		Timezone:    payload.Timezone,
		Lat:         payload.Lat,
		Lon:         payload.Lon,
	}, nil
}

func (s *Service) checkableEgress(ctx context.Context, id string) (Egress, error) {
	if err := s.ensureLoaded(ctx); err != nil {
		return Egress{}, err
	}
	s.mu.RLock()
	value, exists := s.byID[id]
	s.mu.RUnlock()
	if !exists {
		return Egress{}, apperr.New(apperr.NotFound, fmt.Sprintf("egress %q not found", id))
	}
	if !value.Enabled {
		return Egress{}, apperr.New(apperr.InvalidRequest, "egress is disabled")
	}
	if s.kernel.Status().State != engine.StateReady {
		return Egress{}, apperr.New(apperr.KernelUnavailable, "kernel is not ready")
	}
	return value, nil
}

func (s *Service) listenAddress(value Egress) string {
	host := "127.0.0.1"
	if ip := net.ParseIP(s.bind); ip != nil && !ip.IsUnspecified() && !ip.IsLoopback() {
		host = s.bind
	}
	return net.JoinHostPort(host, strconv.Itoa(value.ListenPort))
}
