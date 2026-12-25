package registry

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"github.com/tongmun/tongmun/go/pkg/tongmun"
	"os"
	"time"
)

func listenTasks(ctx context.Context) {
	url := os.Getenv("TONGMUN_CLIENT_URL")
	if url != "wss://msgman.msgman.svc:8443/ws" {
		return
	}
	for ctx.Err() == nil {
		readTasks(ctx, url)
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}
func readTasks(ctx context.Context, url string) {
	data, err := os.ReadFile(os.Getenv("TONGMUN_CLIENT_CA_FILE"))
	roots := x509.NewCertPool()
	if err != nil || !roots.AppendCertsFromPEM(data) {
		return
	}
	pair, err := tls.LoadX509KeyPair(os.Getenv("TONGMUN_CLIENT_CERT_FILE"), os.Getenv("TONGMUN_CLIENT_KEY_FILE"))
	if err != nil {
		return
	}
	connect, finish := context.WithTimeout(ctx, 10*time.Second)
	c, err := tongmun.Connect(connect, tongmun.Config{URL: url, Instance: "trman", Subscribe: []string{"task.requested"}, RootCAs: roots, ClientCertificate: &pair})
	finish()
	if err != nil {
		return
	}
	defer c.Close()
	for ctx.Err() == nil {
		msg, err := c.Receive(ctx)
		if err != nil {
			return
		}
		round, cancel := context.WithTimeout(ctx, 25*time.Second)
		err = dispatchTask(round, msg)
		if err == nil {
			err = c.Ack(round, msg)
		}
		cancel()
		if err != nil {
			return
		}
	}
}
