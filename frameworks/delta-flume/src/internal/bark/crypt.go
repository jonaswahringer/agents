package bark

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"time"
)

// encrypt does what the app undoes: AES-256 in GCM mode, with the characters of
// the key and of the iv taken as bytes.
func encrypt(key string, text map[string]string) (secret, iv string, err error) {
	plain, err := json.Marshal(text)
	if err != nil {
		return "", "", err
	}
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		return "", "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", "", err
	}
	iv = rand.Text()[:gcm.NonceSize()]
	return base64.StdEncoding.EncodeToString(gcm.Seal(nil, []byte(iv), plain, nil)), iv, nil
}

// Apple takes messages for an app only from who has the app's key. Bark's
// author publishes it for everyone who runs a server of their own, so it is no
// secret: https://bark.day.app/#/en-us/cert
const (
	keyID  = "LH4T9V5U4R"
	teamID = "5U8LBRXG3A"
	appKey = `-----BEGIN PRIVATE KEY-----
MIGTAgEAMBMGByqGSM49AgEGCCqGSM49AwEHBHkwdwIBAQQg4vtC3g5L5HgKGJ2+
T1eA0tOivREvEAY2g+juRXJkYL2gCgYIKoZIzj0DAQehRANCAASmOs3JkSyoGEWZ
sUGxFs/4pw1rIlSV2IC19M8u3G5kq36upOwyFWj9Gi3Ejc9d3sC7+SHRqXrEAJow
8/7tRpV+
-----END PRIVATE KEY-----`
)

// pass is what Apple is shown with each message, instead of the key.
type pass struct {
	text string
	made time.Time
}

// passLasts is how long one is used. Apple takes none that is older than an
// hour, and does not want a new one more than every 20 minutes.
const passLasts = 40 * time.Minute

func (b *Bark) shown(now time.Time) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now = now.Round(0) // the time that passes while the machine sleeps counts too
	if age := now.Sub(b.pass.made); age < 0 || age > passLasts {
		text, err := sign(now)
		if err != nil {
			return "", err
		}
		b.pass = pass{text, now}
	}
	return b.pass.text, nil
}

// sign makes a JSON Web Token.
func sign(now time.Time) (string, error) {
	block, _ := pem.Decode([]byte(appKey))
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return "", err
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return "", errors.New("the app's key is of another kind")
	}
	encode := base64.RawURLEncoding.EncodeToString
	text := encode(fmt.Appendf(nil, `{"alg":"ES256","kid":%q}`, keyID)) + "." + encode(fmt.Appendf(nil, `{"iss":%q,"iat":%d}`, teamID, now.Unix()))
	hash := sha256.Sum256([]byte(text))
	r, s, err := ecdsa.Sign(rand.Reader, key, hash[:])
	if err != nil {
		return "", err
	}
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	return text + "." + encode(signature), nil
}
