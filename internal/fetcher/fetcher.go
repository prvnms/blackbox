package fetcher

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Metadata struct{ Title, Description, SiteName string }

var (
	titleRE = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title\s*>`)
	metaRE  = regexp.MustCompile(`(?is)<meta\s+([^>]+)>`)
	attrRE  = regexp.MustCompile(`(?is)([\w:-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
)

// Fetch retrieves a small HTML document while preventing access to private and local networks.
func Fetch(ctx context.Context, raw string) (Metadata, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return Metadata{}, fmt.Errorf("invalid http(s) URL")
	}
	transport := &http.Transport{Proxy: nil, DialContext: safeDial}
	client := &http.Client{Transport: transport, Timeout: 8 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 4 {
			return fmt.Errorf("too many redirects")
		}
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			return fmt.Errorf("unsupported redirect scheme")
		}
		return nil
	}}
	defer transport.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return Metadata{}, err
	}
	req.Header.Set("User-Agent", "BLACKBOX/1.0 (+self-hosted bookmark metadata fetcher)")
	resp, err := client.Do(req)
	if err != nil {
		return Metadata{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Metadata{}, fmt.Errorf("metadata fetch returned HTTP %d", resp.StatusCode)
	}
	if ct := strings.ToLower(resp.Header.Get("Content-Type")); ct != "" && !strings.Contains(ct, "text/html") && !strings.Contains(ct, "application/xhtml") {
		return Metadata{}, fmt.Errorf("URL did not return HTML")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Metadata{}, err
	}
	return Parse(string(b)), nil
}

func safeDial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("hostname has no address records")
	}
	for _, ip := range ips {
		if !publicIP(ip) {
			return nil, fmt.Errorf("URL resolves to a non-public address")
		}
	}
	var last error
	d := net.Dialer{Timeout: 5 * time.Second}
	for _, ip := range ips {
		c, e := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if e == nil {
			return c, nil
		}
		last = e
	}
	return nil, last
}

func publicIP(ip netip.Addr) bool {
	return ip.IsValid() && ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast() && !ip.IsMulticast() && !ip.IsUnspecified()
}

func Parse(html string) Metadata {
	var m Metadata
	if match := titleRE.FindStringSubmatch(html); len(match) > 1 {
		m.Title = clean(match[1])
	}
	for _, tag := range metaRE.FindAllStringSubmatch(html, -1) {
		attrs := map[string]string{}
		for _, a := range attrRE.FindAllStringSubmatch(tag[1], -1) {
			v := a[2]
			if v == "" {
				v = a[3]
			}
			if v == "" {
				v = a[4]
			}
			attrs[strings.ToLower(a[1])] = clean(v)
		}
		key := strings.ToLower(attrs["name"])
		if key == "" {
			key = strings.ToLower(attrs["property"])
		}
		content := attrs["content"]
		switch key {
		case "description", "og:description", "twitter:description":
			if m.Description == "" {
				m.Description = content
			}
		case "og:title", "twitter:title":
			if m.Title == "" {
				m.Title = content
			}
		case "og:site_name":
			m.SiteName = content
		}
	}
	return m
}

func clean(s string) string {
	s = strings.TrimSpace(regexp.MustCompile(`(?is)<[^>]*>`).ReplaceAllString(s, ""))
	r := strings.NewReplacer("&amp;", "&", "&quot;", `"`, "&#39;", "'", "&lt;", "<", "&gt;", ">", "&#x27;", "'")
	return r.Replace(s)
}
