package dvr

import (
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
)

// DigestAuth handles HTTP Digest authentication and CMSID session cookie.
type DigestAuth struct {
	username string
	password string
	cmsid    string // session cookie returned after first auth
}

// NewDigestAuth creates a new digest auth handler.
func NewDigestAuth(username, password string) *DigestAuth {
	return &DigestAuth{
		username: username,
		password: password,
	}
}

// CMSID returns the current session cookie, or empty string if not yet authenticated.
func (d *DigestAuth) CMSID() string {
	return d.cmsid
}

// SetCMSID stores the session cookie from a successful auth response.
func (d *DigestAuth) SetCMSID(cmsid string) {
	d.cmsid = cmsid
}

// ApplyToRequest adds Digest Authorization header and CMSID cookie to the request.
func (d *DigestAuth) ApplyToRequest(req *http.Request, method, uri, realm, nonce, qop string) {
	nc := "00000001"
	var rnd [8]byte
	rand.Read(rnd[:])
	cnonce := hex.EncodeToString(rnd[:])

	ha1 := md5hex(d.username + ":" + realm + ":" + d.password)
	ha2 := md5hex(method + ":" + uri)
	response := md5hex(ha1 + ":" + nonce + ":" + nc + ":" + cnonce + ":" + qop + ":" + ha2)

	auth := fmt.Sprintf(`Digest username="%s", realm="%s", nonce="%s", uri="%s", qop=%s, nc=%s, cnonce="%s", response="%s", algorithm=MD5`,
		d.username, realm, nonce, uri, qop, nc, cnonce, response)
	req.Header.Set("Authorization", auth)

	if d.cmsid != "" {
		req.AddCookie(&http.Cookie{Name: "CMSID", Value: d.cmsid})
	}
}

// ParseWWWAuthenticate extracts realm, nonce, qop from a 401 response header.
func ParseWWWAuthenticate(header string) (realm, nonce, qop string) {
	header = strings.TrimSpace(header)
	if len(header) >= 7 && strings.EqualFold(header[:7], "Digest ") {
		header = header[7:]
	}
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, "realm=") {
			realm = stripQuotes(part[6:])
		} else if strings.HasPrefix(part, "nonce=") {
			nonce = stripQuotes(part[6:])
		} else if strings.HasPrefix(part, "qop=") {
			qop = stripQuotes(part[4:])
		}
	}
	return
}

func stripQuotes(s string) string {
	return strings.Trim(strings.TrimSpace(s), `"`)
}

func md5hex(s string) string {
	return fmt.Sprintf("%x", md5.Sum([]byte(s)))
}
