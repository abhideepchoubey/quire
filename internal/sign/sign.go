// Package sign manages digital IDs and PDF signatures.
package sign

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/digitorus/pdf"
	pdfsign "github.com/digitorus/pdfsign/sign"
	"github.com/digitorus/pdfsign/verify"
	"software.sslmate.com/src/go-pkcs12"
)

// ID describes a digital ID in the user's store. The key itself stays in a
// password-protected PKCS#12 file and is only decrypted while signing.
type ID struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Email      string    `json:"email,omitempty"`
	Org        string    `json:"org,omitempty"`
	Issuer     string    `json:"issuer"`
	SelfSigned bool      `json:"selfSigned"`
	Expires    time.Time `json:"expires"`
}

// Store keeps digital IDs in a private directory.
type Store struct{ Dir string }

// ErrPassword means the ID password was wrong.
var ErrPassword = errors.New("wrong digital ID password")

// List returns the stored IDs.
func (s Store) List() []ID {
	out := []ID{}
	fs, _ := filepath.Glob(filepath.Join(s.Dir, "*.json"))
	for _, f := range fs {
		var id ID
		if b, err := os.ReadFile(f); err == nil && json.Unmarshal(b, &id) == nil && id.ID != "" {
			out = append(out, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (s Store) put(p12 []byte, cert *x509.Certificate) (ID, error) {
	h := sha256.Sum256(cert.Raw)
	id := ID{ID: hex.EncodeToString(h[:8]), Name: cert.Subject.CommonName, Issuer: cert.Issuer.CommonName,
		SelfSigned: bytes.Equal(cert.RawIssuer, cert.RawSubject), Expires: cert.NotAfter}
	if len(cert.EmailAddresses) > 0 {
		id.Email = cert.EmailAddresses[0]
	}
	if len(cert.Subject.Organization) > 0 {
		id.Org = cert.Subject.Organization[0]
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return id, err
	}
	if err := os.WriteFile(filepath.Join(s.Dir, id.ID+".p12"), p12, 0o600); err != nil {
		return id, err
	}
	if err := os.WriteFile(filepath.Join(s.Dir, id.ID+".crt"), cert.Raw, 0o600); err != nil {
		return id, err
	}
	b, err := json.MarshalIndent(id, "", "  ")
	if err != nil {
		return id, err
	}
	return id, os.WriteFile(filepath.Join(s.Dir, id.ID+".json"), b, 0o600)
}

// Create makes a self-signed ID valid for five years.
func (s Store) Create(name, email, org, password string) (ID, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return ID{}, errors.New("enter your name")
	}
	if len(password) < 6 {
		return ID{}, errors.New("choose a password of at least 6 characters")
	}
	key, err := rsa.GenerateKey(rand.Reader, 3072)
	if err != nil {
		return ID{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return ID{}, err
	}
	t := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(5, 0, 0),
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageContentCommitment,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageEmailProtection},
	}
	if org != "" {
		t.Subject.Organization = []string{org}
	}
	if email != "" {
		t.EmailAddresses = []string{email}
	}
	der, err := x509.CreateCertificate(rand.Reader, t, t, key.Public(), key)
	if err != nil {
		return ID{}, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return ID{}, err
	}
	p12, err := pkcs12.Modern.Encode(key, cert, nil, password)
	if err != nil {
		return ID{}, err
	}
	return s.put(p12, cert)
}

// Import stores an existing .p12/.pfx file.
func (s Store) Import(p12 []byte, password string) (ID, error) {
	key, cert, _, err := pkcs12.DecodeChain(p12, password)
	if err != nil {
		return ID{}, decodeErr(err)
	}
	if _, ok := key.(crypto.Signer); !ok {
		return ID{}, errors.New("this file has no usable private key")
	}
	return s.put(p12, cert)
}

func decodeErr(err error) error {
	if errors.Is(err, pkcs12.ErrIncorrectPassword) {
		return ErrPassword
	}
	return fmt.Errorf("not a valid digital ID file: %w", err)
}

func validID(id string) bool {
	_, err := hex.DecodeString(id)
	return err == nil && len(id) == 16
}

// Delete removes an ID from the store.
func (s Store) Delete(id string) error {
	if !validID(id) {
		return errors.New("unknown digital ID")
	}
	for _, x := range []string{".p12", ".crt", ".json"} {
		if err := os.Remove(filepath.Join(s.Dir, id+x)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// Request is one signing operation.
type Request struct {
	ID          string
	Password    string
	DocPassword string // for encrypted documents
	Reason      string
	Location    string
	Contact     string
	TSA         string // optional RFC 3161 timestamp server
	Certify     bool   // lock against later changes
	Page        int    // 0-based
	Rect        [4]float64
	Image       []byte // visible appearance; nil for an invisible signature
}

// Sign appends a signature as an incremental update, so earlier signatures
// stay valid.
func (s Store) Sign(data []byte, r Request) (out []byte, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("could not sign this document: %v", p)
		}
	}()
	if !validID(r.ID) {
		return nil, errors.New("choose a digital ID")
	}
	p12, err := os.ReadFile(filepath.Join(s.Dir, r.ID+".p12"))
	if err != nil {
		return nil, errors.New("unknown digital ID")
	}
	key, cert, chain, err := pkcs12.DecodeChain(p12, r.Password)
	if err != nil {
		return nil, decodeErr(err)
	}
	signer, ok := key.(crypto.Signer)
	if !ok {
		return nil, errors.New("this digital ID has no usable private key")
	}
	if time.Now().After(cert.NotAfter) {
		return nil, errors.New("this digital ID has expired")
	}
	rd := bytes.NewReader(data)
	pr, err := reader(data, r.DocPassword)
	if err != nil {
		return nil, fmt.Errorf("read document: %w", err)
	}
	sd := pdfsign.SignData{
		Signature: pdfsign.SignDataSignature{
			CertType: pdfsign.ApprovalSignature,
			Info: pdfsign.SignDataSignatureInfo{Name: cert.Subject.CommonName, Reason: r.Reason, Location: r.Location,
				ContactInfo: r.Contact, Date: time.Now()},
		},
		Signer: signer, DigestAlgorithm: crypto.SHA256, Certificate: cert,
		CertificateChains: [][]*x509.Certificate{append([]*x509.Certificate{cert}, chain...)},
	}
	if r.Certify {
		sd.Signature.CertType = pdfsign.CertificationSignature
		sd.Signature.DocMDPPerm = pdfsign.AllowFillingExistingFormFieldsAndSignaturesPerms
	}
	if r.TSA != "" {
		sd.TSA = pdfsign.TSA{URL: r.TSA}
	}
	if r.Image != nil {
		sd.Appearance = pdfsign.Appearance{Visible: true, Page: uint32(r.Page + 1), LowerLeftX: r.Rect[0], LowerLeftY: r.Rect[1],
			UpperRightX: r.Rect[2], UpperRightY: r.Rect[3], Image: r.Image}
	}
	var buf bytes.Buffer
	if err := pdfsign.SignWithData(rd, &buf, pr, int64(len(data)), sd); err != nil {
		return nil, fmt.Errorf("sign: %w", err)
	}
	return buf.Bytes(), nil
}

func reader(data []byte, password string) (*pdf.Reader, error) {
	tried := false
	return pdf.NewReaderEncrypted(bytes.NewReader(data), int64(len(data)), func() string {
		if tried {
			return ""
		}
		tried = true
		return password
	})
}

// Status is the result of checking one signature.
type Status struct {
	Name     string     `json:"name"`
	Issuer   string     `json:"issuer"`
	Reason   string     `json:"reason,omitempty"`
	Location string     `json:"location,omitempty"`
	Time     *time.Time `json:"time,omitempty"`
	Valid    bool       `json:"valid"`   // cryptographically intact
	Trusted  bool       `json:"trusted"` // chains to a system root, or is your own ID
	Own      bool       `json:"own"`
	Covers   bool       `json:"covers"` // nothing was appended after signing
	Stamped  bool       `json:"stamped"`
	Problems []string   `json:"problems"`
}

// Verify checks every signature in a document.
func (s Store) Verify(data []byte, password string) (out []Status, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("could not check signatures: %v", p)
		}
	}()
	out = []Status{}
	if !bytes.Contains(data, []byte("ByteRange")) {
		return out, nil
	}
	o := verify.DefaultVerifyOptions()
	o.Password = password
	res, err := verify.VerifyWithOptions(bytes.NewReader(data), int64(len(data)), o)
	if err != nil {
		if strings.Contains(err.Error(), "no digital signature") {
			return out, nil
		}
		return nil, err
	}
	own := map[string]bool{}
	fs, _ := filepath.Glob(filepath.Join(s.Dir, "*.crt"))
	for _, f := range fs {
		if b, err := os.ReadFile(f); err == nil {
			own[string(b)] = true
		}
	}
	for i := range res.Signers {
		g := &res.Signers[i]
		st := Status{Name: g.Name, Reason: g.Reason, Location: g.Location, Time: g.SignatureTime, Valid: g.ValidSignature,
			Trusted: g.TrustedIssuer && !g.RevokedCertificate, Stamped: g.TimestampStatus == "valid", Problems: []string{}}
		if len(g.Certificates) > 0 && g.Certificates[0].Certificate != nil {
			c := g.Certificates[0].Certificate
			if st.Name == "" {
				st.Name = c.Subject.CommonName
			}
			st.Issuer = c.Issuer.CommonName
			st.Own = own[string(c.Raw)]
			if st.Own && !g.RevokedCertificate {
				st.Trusted = true
			}
		}
		for _, e := range g.ValidationErrors {
			if strings.Contains(e.Error(), "certificate chain") || strings.Contains(e.Error(), "unknown authority") {
				if !st.Trusted {
					st.Problems = append(st.Problems, "No recognised authority vouches for this signer")
				}
				continue
			}
			st.Problems = append(st.Problems, e.Error())
		}
		out = append(out, st)
	}
	if n := coveredTo(data); n > 0 {
		for i := range out {
			out[i].Covers = i == len(out)-1 && n >= len(data)-2
		}
	}
	return out, nil
}

// coveredTo returns the end of the widest signed byte range.
func coveredTo(data []byte) int {
	end, at := 0, 0
	for {
		i := bytes.Index(data[at:], []byte("/ByteRange"))
		if i < 0 {
			return end
		}
		at += i + 10
		var a, b, c, d int
		seg := string(data[at:min(at+120, len(data))])
		if k := strings.IndexByte(seg, '['); k >= 0 {
			if n, _ := fmt.Sscanf(strings.TrimSpace(seg[k+1:]), "%d %d %d %d", &a, &b, &c, &d); n == 4 {
				end = max(end, c+d)
			}
		}
	}
}
