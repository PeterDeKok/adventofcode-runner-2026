package vm

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
)

// echoServer answers each line with "echo: <line>".
func echoServer(t *testing.T) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				sc := bufio.NewScanner(c)
				for sc.Scan() {
					fmt.Fprintf(c, "echo: %s\n", sc.Text())
				}
			}()
		}
	}()
	return ln.Addr().String()
}

func TestProxyAllowsOnlyListedHosts(t *testing.T) {
	echo := echoServer(t)
	p, err := StartProxy(t.TempDir(), []string{"proxy.golang.org:443"})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Dial = func(network, addr string) (net.Conn, error) { return net.Dial(network, echo) }
	connect := func(req string) (string, net.Conn) {
		c, err := net.Dial("unix", p.Sock)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(c, req)
		br := bufio.NewReader(c)
		status, _ := br.ReadString('\n')
		for {
			l, err := br.ReadString('\n')
			if err != nil || l == "\r\n" {
				break
			}
		}
		return status, &bufConn{c, br}
	}
	status, c := connect("CONNECT proxy.golang.org:443 HTTP/1.1\r\nHost: proxy.golang.org:443\r\n\r\n")
	if !strings.Contains(status, "200") {
		t.Fatalf("allowed host: %q", status)
	}
	io.WriteString(c, "hi\n")
	if l, _ := bufio.NewReader(c).ReadString('\n'); l != "echo: hi\n" {
		t.Fatalf("tunnel: %q", l)
	}
	c.Close()
	for _, req := range []string{
		"CONNECT evil.example:443 HTTP/1.1\r\nHost: evil.example:443\r\n\r\n",
		"CONNECT proxy.golang.org:80 HTTP/1.1\r\nHost: proxy.golang.org:80\r\n\r\n",
		"GET http://proxy.golang.org/ HTTP/1.1\r\nHost: proxy.golang.org:443\r\n\r\n",
	} {
		if status, c := connect(req); !strings.Contains(status, "403") {
			t.Errorf("%q: %q", strings.Fields(req)[1], status)
		} else {
			c.Close()
		}
	}
	if log := strings.Join(p.Log(), "|"); !strings.Contains(log, "allowed proxy.golang.org:443") || strings.Count(log, "refused") != 3 {
		t.Fatalf("log: %s", log)
	}
}

type bufConn struct {
	net.Conn
	r *bufio.Reader
}

func (b *bufConn) Read(p []byte) (int, error) { return b.r.Read(p) }

// A dev VM's run phase: the closed proxy refuses new connections and cuts
// tunnels opened while it was open.
func TestProxyClosedForRuns(t *testing.T) {
	echo := echoServer(t)
	p, err := StartProxy(t.TempDir(), []string{"proxy.golang.org:443"})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Dial = func(network, addr string) (net.Conn, error) { return net.Dial(network, echo) }
	open := func() (string, *bufio.Reader, net.Conn) {
		c, err := net.Dial("unix", p.Sock)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(c, "CONNECT proxy.golang.org:443 HTTP/1.1\r\nHost: proxy.golang.org:443\r\n\r\n")
		br := bufio.NewReader(c)
		status, _ := br.ReadString('\n')
		for {
			if l, err := br.ReadString('\n'); err != nil || l == "\r\n" {
				break
			}
		}
		return status, br, c
	}
	status, br, tunnel := open()
	if !strings.Contains(status, "200") {
		t.Fatalf("open proxy: %q", status)
	}
	defer tunnel.Close()
	p.SetOpen(false)
	io.WriteString(tunnel, "still there?\n")
	if l, err := br.ReadString('\n'); err == nil {
		t.Fatalf("the tunnel survived closing: %q", l)
	}
	if status, _, c := open(); !strings.Contains(status, "403") {
		t.Fatalf("closed proxy: %q", status)
	} else {
		c.Close()
	}
	p.SetOpen(true)
	if status, _, c := open(); !strings.Contains(status, "200") {
		t.Fatalf("reopened: %q", status)
	} else {
		c.Close()
	}
}
