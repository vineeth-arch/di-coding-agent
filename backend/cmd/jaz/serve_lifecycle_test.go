package main

import (
	"net"
	"net/http"
	"testing"
	"time"

	"go.uber.org/fx"
)

func TestHTTPServerStoppingByItselfShutsDownWithAFailure(t *testing.T) {
	var shutdowner fx.Shutdowner
	app := fx.New(fx.NopLogger, fx.Populate(&shutdowner))
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	stopped := app.Wait()
	serveHTTP(&http.Server{}, listener, shutdowner)
	select {
	case signal := <-stopped:
		if signal.ExitCode == 0 {
			t.Fatal("exit code is 0")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no shutdown after the server failed")
	}
}
