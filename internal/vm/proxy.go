package vm

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Proxy is the build VM's only way out: an HTTPS CONNECT proxy on a Unix
// socket that allows exactly the executor's registry hosts. QEMU forwards the
// guest's ProxyAddr to it (one `aoc vm proxy-pipe` per connection).
type Proxy struct {
	Sock  string
	allow map[string]bool
	ln    net.Listener
	wg    sync.WaitGroup
	mu    sync.Mutex
	log   []string // "allowed host:port" / "refused host:port"
	// Dial connects to an allowed target (tests point it at local servers).
	Dial func(network, addr string) (net.Conn, error)

	closed bool                  // SetOpen(false): refuse everything (a dev VM's run phase)
	live   map[net.Conn]struct{} // open tunnels, cut when the proxy closes
}

// SetOpen opens or closes the proxy. Closing refuses new connections and
// cuts the open ones, so code running in the VM has no way out.
func (p *Proxy) SetOpen(open bool) {
	p.mu.Lock()
	p.closed = !open
	var cut []net.Conn
	if !open {
		for c := range p.live {
			cut = append(cut, c)
		}
	}
	p.mu.Unlock()
	for _, c := range cut {
		c.Close()
	}
}

func (p *Proxy) track(c net.Conn, on bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if on {
		if p.closed {
			return false
		}
		if p.live == nil {
			p.live = map[net.Conn]struct{}{}
		}
		p.live[c] = struct{}{}
		return true
	}
	delete(p.live, c)
	return true
}

// StartProxy listens on dir/proxy.sock.
func StartProxy(dir string, allow []string) (*Proxy, error) {
	p := &Proxy{Sock: filepath.Join(dir, "proxy.sock"), allow: map[string]bool{}}
	for _, a := range allow {
		p.allow[strings.ToLower(a)] = true
	}
	p.Dial = func(network, addr string) (net.Conn, error) { return net.DialTimeout(network, addr, 30*time.Second) }
	ln, err := net.Listen("unix", p.Sock)
	if err != nil {
		return nil, err
	}
	os.Chmod(p.Sock, 0o600)
	p.ln = ln
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			p.wg.Add(1)
			go func() { defer p.wg.Done(); p.handle(c) }()
		}
	}()
	return p, nil
}

// Log returns what the proxy allowed and refused.
func (p *Proxy) Log() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.log...)
}

func (p *Proxy) note(s string) {
	p.mu.Lock()
	p.log = append(p.log, s)
	p.mu.Unlock()
}

func (p *Proxy) handle(c net.Conn) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(30 * time.Second))
	br := bufio.NewReader(c)
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	target := strings.ToLower(req.Host)
	if !p.track(c, true) {
		p.note("refused (closed) " + target)
		fmt.Fprintf(c, "HTTP/1.1 403 Forbidden\r\nContent-Type: text/plain\r\nConnection: close\r\n\r\naoc dev VM: no network while your code runs\n")
		return
	}
	defer p.track(c, false)
	if req.Method != http.MethodConnect || !p.allow[target] {
		p.note("refused " + req.Method + " " + target)
		fmt.Fprintf(c, "HTTP/1.1 403 Forbidden\r\nContent-Type: text/plain\r\nConnection: close\r\n\r\naoc build VM: only HTTPS to %s\n", strings.Join(p.allowed(), ", "))
		return
	}
	up, err := p.Dial("tcp", target)
	if err != nil {
		p.note("failed " + target)
		fmt.Fprintf(c, "HTTP/1.1 502 Bad Gateway\r\nConnection: close\r\n\r\n")
		return
	}
	defer up.Close()
	p.note("allowed " + target)
	c.SetDeadline(time.Time{})
	io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n")
	done := make(chan struct{}, 2)
	go func() { io.Copy(up, br); closeWrite(up); done <- struct{}{} }()
	go func() { io.Copy(c, up); closeWrite(c); done <- struct{}{} }()
	<-done
	<-done
}

func (p *Proxy) allowed() []string {
	var out []string
	for a := range p.allow {
		out = append(out, a)
	}
	return out
}

func closeWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		cw.CloseWrite()
	}
}

// Close stops the proxy.
func (p *Proxy) Close() error {
	err := p.ln.Close()
	p.wg.Wait()
	return err
}

// Pipe connects stdin/stdout to the proxy socket (`aoc vm proxy-pipe`).
func Pipe(sock string, in io.Reader, out io.Writer) error {
	c, err := net.Dial("unix", sock)
	if err != nil {
		return err
	}
	defer c.Close()
	done := make(chan struct{}, 1)
	go func() { io.Copy(c, in); closeWrite(c); done <- struct{}{} }()
	io.Copy(out, c)
	return nil
}
