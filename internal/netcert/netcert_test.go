package netcert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// testCA 生成自签 CA 和由其签发的服务器证书，写入临时 PEM 文件。
func testCA(t *testing.T) (caFile string, serverTLS *httptest.Server) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("生成 CA 私钥失败：%v", err)
	}
	caTemplate := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "trux-test-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatalf("签发 CA 失败：%v", err)
	}

	serverKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("生成服务器私钥失败：%v", err)
	}
	serverTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	serverDER, err := x509.CreateCertificate(rand.Reader, serverTemplate, caTemplate, &serverKey.PublicKey, caKey)
	if err != nil {
		t.Fatalf("签发服务器证书失败：%v", err)
	}

	caFile = filepath.Join(t.TempDir(), "ca.pem")
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	if err := os.WriteFile(caFile, caPEM, 0o600); err != nil {
		t.Fatalf("写 CA 文件失败：%v", err)
	}

	serverTLS = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	serverTLS.TLS = &tls.Config{Certificates: []tls.Certificate{{
		Certificate: [][]byte{serverDER},
		PrivateKey:  serverKey,
	}}}
	serverTLS.StartTLS()
	t.Cleanup(serverTLS.Close)
	return caFile, serverTLS
}

func TestPoolIsNeverNil(t *testing.T) {
	if Pool() == nil {
		t.Fatal("Pool() 不应返回 nil")
	}
	if TLSConfig().RootCAs == nil {
		t.Fatal("TLSConfig().RootCAs 不应为 nil")
	}
}

func TestLoadPoolTrustsInjectedCA(t *testing.T) {
	caFile, serverTLS := testCA(t)
	pool := loadPool([]string{caFile})
	client := &http.Client{
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}},
		Timeout:   5 * time.Second,
	}
	response, err := client.Get(serverTLS.URL)
	if err != nil {
		t.Fatalf("注入 CA 后应能连通 TLS 服务器：%v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("状态码 = %d，期望 200", response.StatusCode)
	}
}

func TestLoadPoolWithoutCAFailsVerification(t *testing.T) {
	_, serverTLS := testCA(t)
	// 不注入测试 CA 时，自签证书必须校验失败（证明校验没有被关闭）。
	client := &http.Client{
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: x509.NewCertPool()}},
		Timeout:   5 * time.Second,
	}
	if _, err := client.Get(serverTLS.URL); err == nil {
		t.Fatal("未注入 CA 时不应信任自签证书")
	}
}

func TestCandidatePathsPreferEnvAndPrefix(t *testing.T) {
	t.Setenv("SSL_CERT_FILE", "/custom/ca.pem")
	t.Setenv("PREFIX", "/termux/prefix")
	paths := candidatePaths()
	if len(paths) < 2 || paths[0] != "/custom/ca.pem" {
		t.Fatalf("候选路径优先顺序不对：%v", paths)
	}
	joined := strings.Join(paths, "\n")
	for _, want := range []string{
		"/termux/prefix/etc/tls/cert.pem",
		"/termux/prefix/etc/ssl/certs/ca-certificates.crt",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("候选路径缺少 %q：%v", want, paths)
		}
	}
}

func TestLoadPoolIgnoresMissingAndInvalidFiles(t *testing.T) {
	invalid := filepath.Join(t.TempDir(), "invalid.pem")
	if err := os.WriteFile(invalid, []byte("not a cert"), 0o600); err != nil {
		t.Fatal(err)
	}
	pool := loadPool([]string{filepath.Join(t.TempDir(), "missing.pem"), invalid})
	if pool == nil {
		t.Fatal("无效/缺失证书文件不应让 Pool 变成 nil")
	}
}
