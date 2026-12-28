package keycloaktest_test

import (
	"net/http"
	"net/url"
)

// localJar returns every cookie to the one test server. Keycloak marks its cookies Secure,
// which browsers honor on http://localhost but net/http/cookiejar does not.
type localJar struct{ cookies map[string]*http.Cookie }

func newLocalJar() *localJar { return &localJar{cookies: map[string]*http.Cookie{}} }

func (j *localJar) SetCookies(_ *url.URL, cookies []*http.Cookie) {
	for _, c := range cookies {
		key := c.Path + " " + c.Name
		if c.MaxAge < 0 || c.Value == "" {
			delete(j.cookies, key)
			continue
		}
		j.cookies[key] = c
	}
}

func (j *localJar) Cookies(u *url.URL) []*http.Cookie {
	var out []*http.Cookie
	for _, c := range j.cookies {
		if len(u.Path) >= len(c.Path) && u.Path[:len(c.Path)] == c.Path {
			out = append(out, &http.Cookie{Name: c.Name, Value: c.Value})
		}
	}

	return out
}
