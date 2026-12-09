package gateway

import (
	"crypto/tls"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// The bridge has its own browser origin and an explicitly pinned upstream.
func (g *ManagementSecurity) startKomariBridge(address string) error {
	port := os.Getenv("FOXRAY_KOMARI_HTTPS_PORT")
	if port == "" || g.app.readonly {
		return nil
	}
	number, err := strconv.Atoi(port)
	host, _, hostErr := net.SplitHostPort(address)
	upstream, parseErr := url.Parse(os.Getenv("FOXRAY_KOMARI_UPSTREAM"))
	if err != nil || hostErr != nil || number < 1024 || number > 65535 || parseErr != nil || upstream.Scheme != "http" || upstream.Hostname() == "" || upstream.User != nil || upstream.RawQuery != "" || upstream.Fragment != "" || (upstream.Path != "" && upstream.Path != "/") {
		return errors.New("Komari HTTPS 转发配置无效")
	}
	g.tls.mu.Lock()
	enabled := g.tls.server != nil
	g.tls.mu.Unlock()
	if !enabled {
		return errors.New("Komari HTTPS 转发需要启用管理 HTTPS")
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(host, port))
	if err != nil {
		return errors.New("Komari HTTPS 转发端口无法监听")
	}
	g.komariUpstream, g.komariPort = upstream, port
	g.komariServer = &http.Server{Handler: g.komariBridgeHandler(upstream), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		g.tls.mu.Lock()
		pem := g.tls.config.PEM
		g.tls.mu.Unlock()
		pair, err := tls.X509KeyPair([]byte(pem), []byte(pem))
		return &pair, err
	}}}
	go func() { _ = g.komariServer.ServeTLS(listener, "", "") }()
	return nil
}

func (g *ManagementSecurity) komariBridgeHandler(upstream *url.URL) http.Handler {
	proxy := &httputil.ReverseProxy{ErrorLog: log.New(io.Discard, "", 0), Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(upstream)
		// Preserve the original signed query encoding.
		r.Out.URL.RawQuery = r.In.URL.RawQuery
		r.Out.Header.Del("Cookie")
		for _, c := range r.In.Cookies() {
			if !strings.HasPrefix(strings.ToLower(c.Name), "foxray_") {
				r.Out.AddCookie(c)
			}
		}
		for _, name := range []string{"Authorization", "Referer", "X-Foxray-UI-Action"} {
			r.Out.Header.Del(name)
		}
		if r.Out.Header.Get("Origin") != "" {
			r.Out.Header.Set("Origin", upstream.Scheme+"://"+upstream.Host)
		}
	}}
	proxy.ModifyResponse = func(res *http.Response) error {
		cookies := res.Cookies()
		res.Header.Del("Set-Cookie")
		for _, c := range cookies {
			if !strings.HasPrefix(strings.ToLower(c.Name), "foxray_") {
				c.Domain = ""
				c.Secure = true
				res.Header.Add("Set-Cookie", c.String())
			}
		}
		if location := res.Header.Get("Location"); location != "" {
			dest, err := url.Parse(location)
			if err != nil || dest.User != nil || (dest.IsAbs() || dest.Host != "") && (!strings.EqualFold(dest.Host, upstream.Host) || dest.Scheme != "" && dest.Scheme != upstream.Scheme) {
				return errors.New("Komari 跳转不在配置的服务内")
			}
			dest.Scheme, dest.Host = "", ""
			if dest.Path == "" && location != "" && strings.Contains(location, "://") {
				dest.Path = "/"
			}
			res.Header.Set("Location", dest.String())
		}
		res.Header.Set("Referrer-Policy", "no-referrer")
		res.Header.Set("Cache-Control", "no-store")
		return nil
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, _ error) {
		http.Error(w, "Komari 服务暂不可用", http.StatusBadGateway)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(host)
		if r.TLS == nil || err != nil || ip == nil || !(ip.IsLoopback() || ip.IsPrivate()) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(w, "访问受限", 403)
			return
		}
		user, initial, ok, mode := g.readSession(r)
		if !ok || initial || mode == "off" || user == "" {
			http.Error(w, "请先登录 FoXray", 401)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "https://"+r.Host {
			http.Error(w, "来源校验失败", 403)
			return
		}
		if r.Method == http.MethodConnect || strings.HasPrefix(r.URL.Path, "//") {
			http.Error(w, "请求无效", 400)
			return
		}
		proxy.ServeHTTP(w, r)
	})
}

func (g *ManagementSecurity) komariEmbedAddress(r *http.Request, address string) string {
	if g.komariUpstream == nil {
		return ""
	}
	target, err := url.Parse(address)
	if err != nil || target.Scheme != g.komariUpstream.Scheme || !strings.EqualFold(target.Host, g.komariUpstream.Host) {
		return ""
	}
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	if host == "" {
		return ""
	}
	target.Scheme, target.Host = "https", net.JoinHostPort(strings.Trim(host, "[]"), g.komariPort)
	return target.String()
}
