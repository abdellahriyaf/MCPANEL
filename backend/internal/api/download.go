package api

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
)

// Server software may only come from these projects.
var downloadDomains = []string{"mojang.com", "papermc.io", "fabricmc.net", "quiltmc.org", "minecraftforge.net", "neoforged.net"}

func trustedURL(u *url.URL) bool {
	if u.Scheme == "https" {
		for _, d := range downloadDomains {
			if u.Hostname() == d || strings.HasSuffix(u.Hostname(), "."+d) {
				return true
			}
		}
	}
	// The configured sources themselves (tests point these at a local server).
	for _, base := range []string{mojangList, fabricMeta, paperAPI, quiltMeta, forgeMaven, neoMaven} {
		if b, err := url.Parse(base); err == nil && b.Scheme == u.Scheme && b.Host == u.Host {
			return true
		}
	}
	return false
}

func trustedLink(link string) bool {
	u, err := url.Parse(link)
	return err == nil && trustedURL(u)
}

func checkRedirect(r *http.Request, via []*http.Request) error {
	if len(via) >= 5 || !trustedURL(r.URL) {
		return errors.New("redirect to an untrusted address")
	}
	return nil
}
