package exitpolicy

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"
)

// IPInfoFallback is the persisted opt-in to sending the measured IP to ipinfo.io.
type LookupOptions struct{ IPInfoFallback bool }

const IPInfoFallbackHost = "ipinfo.io"

func Lookup(ctx context.Context, client *http.Client, address net.IP) (Location, error) {
	return LookupWithOptions(ctx, client, address, LookupOptions{})
}

func LookupWithOptions(ctx context.Context, client *http.Client, address net.IP, options LookupOptions) (Location, error) {
	if err := ctx.Err(); err != nil {
		return Location{}, err
	}
	// Matching local evidence or a broken prefix table must never trigger a lookup.
	if address.To4() == nil || !address.IsGlobalUnicast() || address.IsPrivate() || mainlandListError != nil {
		return Location{}, errors.New("无法在本机核验出口地址，外网保持关闭")
	}
	if state, message := CheckExitCountry(address.String(), nil); state == Failed {
		return Location{}, errors.New(message)
	}
	if !options.IPInfoFallback {
		return Location{}, errors.New("缺少获准的出口定位服务，无法确认出口国家或地区，外网保持关闭")
	}
	isolated := *client
	isolated.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	loc, err := queryLocation(ctx, &isolated, address)
	if ctx.Err() != nil {
		return Location{}, ctx.Err()
	}
	if err != nil {
		return Location{}, fmt.Errorf("出口定位服务 %s 查询失败，外网保持关闭：%w", IPInfoFallbackHost, err)
	}
	return loc, nil
}

func queryLocation(ctx context.Context, client *http.Client, address net.IP) (Location, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var (
		mu                  sync.Mutex
		tlsStarted, tlsDone bool
	)
	trace := &httptrace.ClientTrace{
		TLSHandshakeStart: func() {
			mu.Lock()
			tlsStarted = true
			mu.Unlock()
		},
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
			if err == nil {
				mu.Lock()
				tlsDone = true
				mu.Unlock()
			}
		},
	}
	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), http.MethodGet, "https://"+IPInfoFallbackHost+"/"+address.String()+"/json", nil)
	if err != nil {
		return Location{}, errors.New("查询地址无效")
	}
	r, err := client.Do(req)
	if err != nil {
		mu.Lock()
		inTLS := tlsStarted && !tlsDone
		mu.Unlock()
		if inTLS {
			var netErr net.Error
			if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
				return Location{}, errors.New("TLS 握手超时")
			}
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return Location{}, errors.New("TLS 握手失败（EOF）")
			}
			return Location{}, errors.New("TLS 握手失败")
		}
		return Location{}, errors.New("连接失败或超时")
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return Location{}, fmt.Errorf("HTTP %d", r.StatusCode)
	}
	var v struct {
		Error    bool   `json:"error"`
		Bogon    bool   `json:"bogon"`
		IP       string `json:"ip"`
		Country  string `json:"country"`
		Timezone string `json:"timezone"`
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, (128<<10)+1))
	if err != nil || len(body) > 128<<10 || json.Unmarshal(body, &v) != nil || v.Error || v.Bogon || !net.ParseIP(v.IP).Equal(address) {
		return Location{}, errors.New("响应无效或 IP 不匹配")
	}
	country := strings.ToUpper(strings.TrimSpace(v.Country))
	if len(country) != 2 || country[0] < 'A' || country[0] > 'Z' || country[1] < 'A' || country[1] > 'Z' {
		return Location{}, errors.New("缺少有效国家或地区")
	}
	timezone := v.Timezone
	if timezone == "" || timezone == "Local" {
		return Location{}, errors.New("缺少有效时区")
	}
	if _, err = time.LoadLocation(timezone); err != nil {
		return Location{}, errors.New("缺少有效时区")
	}
	return Location{IP: address.String(), Country: country, CountryCode: country, Timezone: timezone, CheckedAt: time.Now()}, nil
}
