package hypcore

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestClientTimeoutReportsActualTimeoutAndEndpoint 验证超时错误：
// 带 TIMEOUT 码、写明实际生效的毫秒数与端点，且绝不再误诊为「服务未运行」。
func TestClientTimeoutReportsActualTimeoutAndEndpoint(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	t.Cleanup(func() {
		close(release)
		server.Close()
	})

	client := newRPCClient(server.URL, "secret", 1)
	_, err := client.call(context.Background(), "hypercortex.trash.list", nil)
	if err == nil {
		t.Fatal("expected timeout error")
	}
	if code := errorCode(err); code != CodeTimeout {
		t.Fatalf("code = %q, want %q (err = %v)", code, CodeTimeout, err)
	}
	message := err.Error()
	for _, fragment := range []string{"请求超时", "timeoutMs=1", server.URL, "--timeout-ms"} {
		if !strings.Contains(message, fragment) {
			t.Fatalf("timeout message %q missing %q", message, fragment)
		}
	}
	if strings.Contains(message, "正在运行") {
		t.Fatalf("timeout message must not blame a stopped service: %q", message)
	}
}

// TestClientConnectionRefusedReportsConnectionCode 验证连接被拒绝：
// 带 CONNECTION_FAILED 码并提示确认服务运行与端口，与超时文案严格区分。
func TestClientConnectionRefusedReportsConnectionCode(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	endpoint := "http://" + listener.Addr().String()
	listener.Close() // 端口关闭后连接会被拒绝。

	client := newRPCClient(endpoint, "secret", 3000)
	_, err = client.call(context.Background(), "hypercortex.trash.list", nil)
	if err == nil {
		t.Fatal("expected connection error")
	}
	if code := errorCode(err); code != CodeConnectionFailed {
		t.Fatalf("code = %q, want %q (err = %v)", code, CodeConnectionFailed, err)
	}
	message := err.Error()
	for _, fragment := range []string{"无法连接 HyperCortex 外部访问服务", endpoint, "正在运行", "开放端口"} {
		if !strings.Contains(message, fragment) {
			t.Fatalf("connection message %q missing %q", message, fragment)
		}
	}
	if strings.Contains(message, "timeoutMs=") {
		t.Fatalf("connection message must not look like a timeout: %q", message)
	}
}

// TestClientDNSFailureReportsDNSFailed 验证主机名解析失败归入 DNS_FAILED。
func TestClientDNSFailureReportsDNSFailed(t *testing.T) {
	client := newRPCClient("http://hyp-cli-dns-probe.invalid", "secret", 3000)
	_, err := client.call(context.Background(), "hypercortex.trash.list", nil)
	if err == nil {
		t.Fatal("expected DNS error")
	}
	if code := errorCode(err); code != CodeDNSFailed {
		t.Fatalf("code = %q, want %q (err = %v)", code, CodeDNSFailed, err)
	}
	if !strings.Contains(err.Error(), "主机名") {
		t.Fatalf("DNS message = %q", err.Error())
	}
}

// TestClientInvalidResponseReportsInvalidResponse 验证非 JSON 响应归入 INVALID_RESPONSE。
func TestClientInvalidResponseReportsInvalidResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html>not json</html>"))
	}))
	t.Cleanup(server.Close)

	client := newRPCClient(server.URL, "secret", 3000)
	_, err := client.call(context.Background(), "hypercortex.trash.list", nil)
	if err == nil {
		t.Fatal("expected invalid response error")
	}
	if code := errorCode(err); code != CodeInvalidResponse {
		t.Fatalf("code = %q, want %q (err = %v)", code, CodeInvalidResponse, err)
	}
	if !strings.Contains(err.Error(), server.URL) {
		t.Fatalf("invalid response message should carry endpoint: %q", err.Error())
	}
}

// TestClientPassesThroughBackendErrorCode 验证后端错误信封中的错误码原样透传。
func TestClientPassesThroughBackendErrorCode(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":false,"error":{"message":"笔记不存在","code":"NOTE_NOT_FOUND"}}`))
	}))
	t.Cleanup(server.Close)

	client := newRPCClient(server.URL, "secret", 3000)
	_, err := client.call(context.Background(), "hypercortex.notes.loadManifest", nil)
	if err == nil {
		t.Fatal("expected backend error")
	}
	if code := errorCode(err); code != CodeNoteNotFound {
		t.Fatalf("code = %q, want %q", code, CodeNoteNotFound)
	}
	if !strings.Contains(err.Error(), "笔记不存在") {
		t.Fatalf("message = %q", err.Error())
	}
}

// TestClientHonorsCallerDeadline 验证调用方自带截止时间时以它为准：
// 超时诊断报告的毫秒数来自上下文截止时间，而非客户端默认超时。
func TestClientHonorsCallerDeadline(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	t.Cleanup(func() {
		close(release)
		server.Close()
	})

	client := newRPCClient(server.URL, "secret", 60000)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	_, err := client.call(ctx, "hypercortex.trash.list", nil)
	if err == nil {
		t.Fatal("expected deadline error")
	}
	if code := errorCode(err); code != CodeTimeout {
		t.Fatalf("code = %q, want %q (err = %v)", code, CodeTimeout, err)
	}
	if !strings.Contains(err.Error(), "timeoutMs=") {
		t.Fatalf("message = %q", err.Error())
	}
}
