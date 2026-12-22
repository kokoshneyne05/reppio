package netcompat

import (
	"io"
	"net"
	"testing"
	"time"
)

type acceptResult struct {
	conn net.Conn
	err  error
}

func startAccept(listener net.Listener) <-chan acceptResult {
	result := make(chan acceptResult, 1)
	go func() {
		conn, err := listener.Accept()
		result <- acceptResult{conn, err}
	}()
	return result
}

func receiveAccept(t *testing.T, result <-chan acceptResult) acceptResult {
	t.Helper()
	select {
	case got := <-result:
		return got
	case <-time.After(5 * time.Second):
		t.Fatal("Accept did not return")
		return acceptResult{}
	}
}

func TestListen(t *testing.T) {
	listener, err := Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	result := startAccept(listener)
	client, err := net.DialTimeout("tcp", listener.Addr().String(), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	got := receiveAccept(t, result)
	if got.err != nil {
		t.Fatal(got.err)
	}
	defer got.conn.Close()
	got.conn.SetDeadline(time.Now().Add(5 * time.Second))
	client.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := client.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	data := make([]byte, 5)
	if _, err := io.ReadFull(got.conn, data); err != nil || string(data) != "hello" {
		t.Fatalf("received %q, %v", data, err)
	}
	if got.conn.RemoteAddr().String() != client.LocalAddr().String() {
		t.Fatal("accepted connection lost its peer address")
	}
}

func TestListenRejectsInvalidNetwork(t *testing.T) {
	if _, err := Listen("invalid", "127.0.0.1:0"); err == nil {
		t.Fatal("invalid network accepted")
	}
}

func TestBoundAddresses(t *testing.T) {
	for _, tc := range []struct {
		network, address string
	}{
		{"tcp4", "0.0.0.0:0"},
		{"tcp6", "[::]:0"},
		{"tcp", "0.0.0.0:0"},
	} {
		t.Run(tc.network, func(t *testing.T) {
			listener, err := Listen(tc.network, tc.address)
			if err != nil {
				if tc.network == "tcp6" {
					t.Skipf("IPv6 unavailable: %v", err)
				}
				t.Fatal(err)
			}
			defer listener.Close()

			want := listener.Addr().String()
			address := listener.Addr().(*net.TCPAddr)
			if tc.network == "tcp" && address.IP.Equal(net.IPv6zero) {
				_, port, _ := net.SplitHostPort(want)
				connection, err := net.DialTimeout("tcp4", net.JoinHostPort("127.0.0.1", port), time.Second)
				if err == nil {
					connection.Close()
					want = net.JoinHostPort("0.0.0.0", port) + ", " + want
				}
			}
			if got := BoundAddresses(listener); got != want {
				t.Errorf("BoundAddresses = %q, want %q", got, want)
			}
		})
	}
}
