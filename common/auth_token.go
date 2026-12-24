package common

import (
	"bytes"
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"os"
	"strings"
	"time"
)

func generateRandom(n int) []byte {
	key := make([]byte, n)
	rand.Read(key)
	return key
}

func loadEdKey(name string) ed25519.PrivateKey {
	var priv ed25519.PrivateKey

	privPEM, err := os.ReadFile(name + ".pem")
	if err != nil {
		if !os.IsNotExist(err) {
			panic(err)
		}

		_, priv, err = ed25519.GenerateKey(nil)
		if err != nil {
			panic(err)
		}
		privDER, err := x509.MarshalPKCS8PrivateKey(priv)
		if err != nil {
			panic(err)
		}
		err = os.WriteFile(name+".pem", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER}), 0400)
		if err != nil {
			panic(err)
		}
	} else {
		privBlock, _ := pem.Decode(privPEM)
		privAny, err := x509.ParsePKCS8PrivateKey(privBlock.Bytes)
		if err != nil {
			panic(err)
		}
		priv = privAny.(ed25519.PrivateKey)
	}

	return priv
}

var (
	authKey = loadEdKey("auth")

	loginTicketKey   = generateRandom(16)
	loginTicketIV    = generateRandom(16)
	loginTicketMagic = generateRandom(4)
)

var (
	ErrTokenSignature = errors.New("invalid auth token or login ticket signature")
	ErrTokenExpired   = errors.New("auth token or login ticket expired")
	ErrTokenLength    = errors.New("invalid auth token or login ticket length")
)

type NASAuthToken struct {
	IssueTime         uint64
	WFCID             uint64
	ProfileID         uint32
	ConsoleFriendCode uint64
	Region            byte
	Lang              byte
	UnitCode          byte
	GameCode          [4]byte
	Challenge         [8]byte
	InGameScreenName  [64]byte
}

var nasAuthTokenSize = binary.Size(NASAuthToken{})

func (t NASAuthToken) Marshal() string {
	t.IssueTime = uint64(time.Now().UTC().Unix())

	var buf bytes.Buffer
	ShouldNotError(binary.Write(&buf, binary.LittleEndian, t))

	signature, err := authKey.Sign(nil, buf.Bytes(), crypto.Hash(0))
	ShouldNotError(err)
	buf.Write(signature)

	return "NDS" + Base64DwcEncoding.EncodeToString(buf.Bytes())
}

func (t *NASAuthToken) Unmarshal(data string) error {
	data, ok := strings.CutPrefix(data, "NDS")
	if !ok {
		return ErrTokenLength
	}

	blob, err := Base64DwcEncoding.DecodeString(data)
	if err != nil {
		return err
	}
	if len(blob) < nasAuthTokenSize {
		return ErrTokenLength
	}

	if !ed25519.Verify(authKey.Public().(ed25519.PublicKey), blob[:nasAuthTokenSize], blob[nasAuthTokenSize:]) {
		return ErrTokenSignature
	}

	err = binary.Read(bytes.NewReader(blob[:nasAuthTokenSize]), binary.LittleEndian, t)
	if err != nil {
		return err
	}

	issueTime := time.Unix(int64(t.IssueTime), 0)
	if time.Since(issueTime) >= time.Minute*10 || issueTime.After(time.Now()) {
		return ErrTokenExpired
	}

	return nil
}

type GPCMLoginTicket struct {
	IssueTime uint64
	ProfileID uint32
	Magic     [4]byte
}

var gpcmLoginTicketSize = (binary.Size(GPCMLoginTicket{}) + aes.BlockSize - 1) & ^(aes.BlockSize - 1)

func (t GPCMLoginTicket) Marshal() string {
	t.IssueTime = uint64(time.Now().UTC().Unix())
	copy(t.Magic[:], loginTicketMagic)

	var buf bytes.Buffer
	ShouldNotError(binary.Write(&buf, binary.LittleEndian, t))

	// Pad to CBC block size
	data := append(buf.Bytes(), make([]byte, gpcmLoginTicketSize-len(buf.Bytes()))...)

	block, err := aes.NewCipher(loginTicketKey)
	ShouldNotError(err)
	cipher.NewCBCEncrypter(block, loginTicketIV).CryptBlocks(data, data)

	return base64.StdEncoding.EncodeToString(data)
}

func (t *GPCMLoginTicket) Unmarshal(ticket string) error {
	blob, err := base64.StdEncoding.DecodeString(ticket)
	if err != nil {
		return err
	}

	if len(blob) != gpcmLoginTicketSize {
		return ErrTokenLength
	}

	block, err := aes.NewCipher(loginTicketKey)
	ShouldNotError(err)
	cipher.NewCBCDecrypter(block, loginTicketIV).CryptBlocks(blob, blob)

	reader := bytes.NewReader(blob)
	if err := binary.Read(reader, binary.LittleEndian, t); err != nil {
		return err
	}

	if !bytes.Equal(t.Magic[:], loginTicketMagic) {
		return ErrTokenSignature
	}

	issueTime := time.Unix(int64(t.IssueTime), 0)
	if time.Since(issueTime) >= time.Hour*48 || issueTime.After(time.Now()) {
		return ErrTokenExpired
	}

	return nil
}
