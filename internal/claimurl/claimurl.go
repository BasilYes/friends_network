// Package claimurl encodes and parses lighthouse claim links.
package claimurl

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// ClaimURL is the parsed components of a lighthouse claim link.
type ClaimURL struct {
	Host string
	Port int
	PIN  string
	Code string
}

// Encode renders a claim link.
func Encode(host string, port int, pin, code string) string {
	q := url.Values{}
	q.Set("host", host)
	q.Set("port", strconv.Itoa(port))
	q.Set("pin", pin)
	q.Set("code", code)
	return "friendsnet-lighthouse://claim?" + q.Encode()
}

// Parse accepts a friendsnet-lighthouse link or an https claim URL.
func Parse(link string) (*ClaimURL, error) {
	link = strings.TrimSpace(link)
	if link == "" {
		return nil, errors.New("empty claim URL")
	}
	u, err := url.Parse(link)
	if err != nil {
		return nil, err
	}
	c := &ClaimURL{}
	c.Host = u.Query().Get("host")
	if c.Host == "" {
		c.Host = u.Hostname()
	}
	if p := u.Query().Get("port"); p != "" {
		c.Port, err = strconv.Atoi(p)
		if err != nil {
			return nil, fmt.Errorf("bad claim port: %w", err)
		}
	}
	if c.Port == 0 {
		c.Port, _ = strconv.Atoi(u.Port())
	}
	if c.Port == 0 {
		c.Port = 9443
	}
	c.PIN = u.Query().Get("pin")
	c.Code = u.Query().Get("code")
	if c.Code == "" {
		c.Code = strings.TrimPrefix(u.Fragment, "code=")
	}
	if c.Host == "" || c.Code == "" {
		return nil, errors.New("claim URL is missing host or code")
	}
	if c.PIN == "" {
		return nil, errors.New("claim URL is missing its TLS pin")
	}
	return c, nil
}
