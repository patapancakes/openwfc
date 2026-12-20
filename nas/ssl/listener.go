package ssl

import (
	"crypto/rsa"
	"net"

	_ "embed"
)

func NewListener(addr string, leaf, authority []byte, leafKey *rsa.PrivateKey) (*Listener, error) {
	var l Listener
	var err error

	l.Listener, err = net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}

	l.authorityCert = authority

	l.cert = leaf
	l.key = leafKey

	return &l, nil
}

type Listener struct {
	net.Listener

	authorityCert []byte

	cert []byte
	key  *rsa.PrivateKey
}

func (l *Listener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}

		conn := Conn{Conn: c, listener: l}

		err = conn.handshake()
		if err != nil {
			c.Close()
			continue
		}

		return &conn, err
	}
}
