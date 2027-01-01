// Package provision installs the bundled collector on one administrator-selected Linux host.
package provision

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

type Target struct {
	IP   string `json:"ip"`
	Port int    `json:"port"`
}

func (t Target) Address() (string, error) {
	ip, err := netip.ParseAddr(t.IP)
	if err != nil || ip.Zone() != "" || (!ip.IsGlobalUnicast() && !ip.IsLoopback()) || ip.Is4In6() {
		return "", errors.New("Tek bir Linux makinesinin IP adresini girin.")
	}
	if t.Port == 0 {
		t.Port = 22
	}
	if t.Port < 1 || t.Port > 65535 {
		return "", errors.New("SSH portu 1 ile 65535 arasında olmalı.")
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(t.Port)), nil
}

type Request struct {
	Target
	Username     string `json:"username"`
	Password     string `json:"password"`
	PrivateKey   string `json:"privateKey,omitempty"`
	Passphrase   string `json:"passphrase,omitempty"`
	SudoPassword string `json:"sudoPassword,omitempty"`
	Fingerprint  string `json:"fingerprint"`
	Docker       bool   `json:"docker"`
	Nvidia       bool   `json:"nvidia"`
}

var (
	account         = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.@-]{0,127}$`)
	fingerprint     = regexp.MustCompile(`^SHA256:[A-Za-z0-9+/]{43}$`)
	errMismatch     = errors.New("SSH sunucu anahtarı değişti. Parola gönderilmedi. Makine kimliğini yeniden doğrulayın.")
	errNoConnection = errors.New("SSH bağlantısı kurulamadı. IP adresini, portu ve ağ erişimini kontrol edin.")
)

func (r Request) Validate() error {
	if _, err := r.Address(); err != nil {
		return err
	}
	if len(r.PrivateKey) > 32768 || len(r.Passphrase) > 1024 || len(r.SudoPassword) > 1024 || strings.ContainsAny(r.SudoPassword, "\x00\r\n") {
		return errors.New("SSH anahtarı veya parola alanı geçersiz.")
	}
	if (r.PrivateKey == "") == (r.Password == "") || (r.PrivateKey == "" && (r.Passphrase != "" || r.SudoPassword != "")) {
		return errors.New("SSH parolası veya özel anahtardan yalnızca birini seçin.")
	}
	if !account.MatchString(r.Username) || len(r.Password) > 1024 || strings.ContainsAny(r.Password, "\x00\r\n") {
		return errors.New("Geçerli bir Linux kullanıcı adı ve SSH bilgisi girin.")
	}
	if !fingerprint.MatchString(r.Fingerprint) {
		return errors.New("Önce SSH sunucu anahtarını doğrulayın.")
	}
	return nil
}

// Private key material is parsed in the worker, after rate limiting. It is
// never passed to sudo or included in the bundle or the persisted job.
func (r Request) authentication() (ssh.AuthMethod, error) {
	if r.PrivateKey == "" {
		return ssh.Password(r.Password), nil
	}
	var signer ssh.Signer
	var err error
	if r.Passphrase == "" {
		signer, err = ssh.ParsePrivateKey([]byte(r.PrivateKey))
	} else {
		signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(r.PrivateKey), []byte(r.Passphrase))
	}
	if err != nil {
		return nil, errors.New("SSH özel anahtarı okunamadı. Dosya biçimini ve anahtar parolasını kontrol edin.")
	}
	return ssh.PublicKeys(signer), nil
}
func (r Request) PrivilegePassword() string {
	if r.PrivateKey != "" {
		return r.SudoPassword
	}
	return r.Password
}

type Key struct {
	Algorithm   string `json:"algorithm"`
	Fingerprint string `json:"fingerprint"`
}

func connect(ctx context.Context, addr string, cfg *ssh.ClientConfig) (*ssh.Client, error) {
	dial := net.Dialer{Timeout: 6 * time.Second}
	socket, err := dial.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, errNoConnection
	}
	stop := context.AfterFunc(ctx, func() { socket.Close() })
	defer stop()
	socket.SetDeadline(time.Now().Add(12 * time.Second))
	conn, chans, requests, err := ssh.NewClientConn(socket, addr, cfg)
	if err != nil {
		socket.Close()
		if errors.Is(err, errMismatch) {
			return nil, errMismatch
		}
		if strings.Contains(err.Error(), "unable to authenticate") {
			return nil, errors.New("SSH girişini doğrulayamadık. Kullanıcı adını ve seçilen SSH giriş yöntemini kontrol edin.")
		}
		return nil, errNoConnection
	}
	if deadline, ok := ctx.Deadline(); ok {
		socket.SetDeadline(deadline)
	} else {
		socket.SetDeadline(time.Now().Add(90 * time.Second))
	}
	return ssh.NewClient(conn, chans, requests), nil
}

// Identify aborts the first handshake before user authentication.
func Identify(ctx context.Context, t Target) (Key, error) {
	addr, err := t.Address()
	if err != nil {
		return Key{}, err
	}
	var result Key
	c, err := connect(ctx, addr, &ssh.ClientConfig{
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
			result = Key{Algorithm: k.Type(), Fingerprint: ssh.FingerprintSHA256(k)}
			return errors.New("identity captured")
		},
	})
	if c != nil {
		c.Close()
	}
	if result.Fingerprint == "" {
		return Key{}, err
	}
	return result, nil
}

type Remote struct {
	client *ssh.Client
	Arch   string
}

func (r *Remote) Close() { r.client.Close() }

func Open(ctx context.Context, req Request) (*Remote, error) {
	return open(ctx, req, false)
}

func OpenInstalled(ctx context.Context, req Request) (*Remote, error) {
	return open(ctx, req, true)
}

func open(ctx context.Context, req Request, installed bool) (*Remote, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	auth, err := req.authentication()
	if err != nil {
		return nil, err
	}
	addr, _ := req.Address()
	c, err := connect(ctx, addr, &ssh.ClientConfig{
		User: req.Username, Auth: []ssh.AuthMethod{auth},
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			if ssh.FingerprintSHA256(key) != req.Fingerprint {
				return errMismatch
			}
			return nil
		},
	})
	if err != nil {
		return nil, err
	}
	r := &Remote{client: c}
	if err = r.check(req.Docker, installed); err != nil {
		r.Close()
		return nil, err
	}
	return r, nil
}

const checkHost = `
test "$(uname -s)" = Linux && test -d /run/systemd/system || exit 21
for tool in systemctl journalctl tar bash flock; do command -v "$tool" >/dev/null || exit 21; done
if test "$(id -u)" != 0; then command -v sudo >/dev/null || exit 22; fi
getent group systemd-journal >/dev/null || exit 23
uname -m
`
const checkNew = `
test ! -e /var/lib/logscope-agent && test ! -L /var/lib/logscope-agent && test ! -e /usr/local/bin/logscope-agent && test ! -e /etc/systemd/system/logscope-agent.service || exit 24
`
const checkDocker = `
command -v docker >/dev/null && getent group docker >/dev/null && test -S /var/run/docker.sock || exit 25
`

func (r *Remote) check(docker, installed bool) error {
	session, err := r.client.NewSession()
	if err != nil {
		return errNoConnection
	}
	defer session.Close()
	cmd := checkHost
	if !installed {
		cmd += checkNew
	}
	if docker {
		cmd += checkDocker
	}
	reader, err := session.StdoutPipe()
	if err != nil || session.Start(cmd) != nil {
		return errNoConnection
	}
	out, err := io.ReadAll(io.LimitReader(reader, 512))
	if err != nil || len(out) >= 512 {
		return errNoConnection
	}
	if err = session.Wait(); err != nil {
		var status *ssh.ExitError
		if errors.As(err, &status) {
			switch status.ExitStatus() {
			case 21:
				return errors.New("Linux, systemd, journald, Bash, tar ve flock gerekli.")
			case 22:
				return errors.New("Kurulum için root veya sudo erişimi gerekli.")
			case 23:
				return errors.New("Hedefte systemd-journal grubu bulunamadı.")
			case 24:
				return errors.New("Bu makinede Logscope zaten kurulu. Mevcut ajan değiştirilmedi.")
			case 25:
				return errors.New("Docker CLI, docker grubu veya soketi bulunamadı. Docker seçimini kaldırarak tekrar deneyebilirsiniz.")
			}
		}
		return errors.New("Hedef makinenin kurulum gereksinimleri doğrulanamadı.")
	}
	switch strings.TrimSpace(string(out)) {
	case "x86_64", "amd64":
		r.Arch = "amd64"
	case "aarch64", "arm64":
		r.Arch = "arm64"
	default:
		return errors.New("Yalnızca Linux amd64 ve arm64 desteklenir.")
	}
	return nil
}

// This command is constant. Only the built-in release files are streamed to
// a root-owned working directory. No form value enters a shell command.
const installCommand = `
if [ "$(id -u)" = 0 ]; then
  set -- /bin/bash
else
  set -- sudo -k -S -p "LOGSCOPE_PASSWORD_REQUIRED
" -- /bin/bash
fi
exec "$@" -c '
set -eu
umask 077
work=$(mktemp -d /var/tmp/logscope.XXXXXXXX)
cleanup() {
  for file in logscope-agent logscope-agent.sig verify-agent.sh logscope-agent.service install-agent.sh agent-ca.pem docker nvidia input maintain-agent.sh kubernetes-access.py expected ca.conf docker.conf nvidia.conf queue.conf next.env; do
    if test -f "$work/$file"; then unlink "$work/$file"; fi
  done
  rmdir "$work" || true
}
trap cleanup EXIT
cd "$work"
printf "LOGSCOPE_READY\n"
tar -xf -
if test -f maintain-agent.sh; then
  LOGSCOPE_REMOTE_MAINTENANCE=1 /bin/bash ./maintain-agent.sh
  exit 0
fi
set --
if test -f docker; then set -- --docker; fi
if test -f nvidia; then set -- "$@" --nvidia; fi
LOGSCOPE_REMOTE_INSTALL=1 /bin/bash ./install-agent.sh "$@" <input
' 2>&1
`

func (r *Remote) Install(password string, bundle io.Reader) error {
	session, err := r.client.NewSession()
	if err != nil {
		return errNoConnection
	}
	defer session.Close()
	in, err := session.StdinPipe()
	if err != nil {
		return errNoConnection
	}
	out, err := session.StdoutPipe()
	if err != nil || session.Start(installCommand) != nil {
		return errNoConnection
	}
	lines := bufio.NewReader(io.LimitReader(out, 16384))
	prompted := false
	for {
		line, err := lines.ReadString('\n')
		if err != nil {
			return errors.New("Kurulum yetkisi alınamadı. Root veya sudo yetkisi gerekli.")
		}
		switch strings.TrimSpace(line) {
		case "LOGSCOPE_PASSWORD_REQUIRED":
			if password == "" {
				return errors.New("Bu kullanıcı için sudo parolası gerekli.")
			}
			if prompted {
				return errors.New("sudo parolayı kabul etmedi.")
			}
			prompted = true
			if _, err = fmt.Fprintln(in, password); err != nil {
				return errNoConnection
			}
		case "LOGSCOPE_READY":
			if _, err = io.Copy(in, bundle); err != nil {
				return errors.New("Ajan paketi aktarılamadı.")
			}
			in.Close()
			_, _ = io.Copy(io.Discard, lines)
			if err = session.Wait(); err != nil {
				var status *ssh.ExitError
				if errors.As(err, &status) {
					switch status.ExitStatus() {
					case 42:
						return errors.New("Makine merkezi HTTPS üzerinden doğrulayamadı. Merkez adresini, sertifikayı ve ağ erişimini kontrol edin.")
					case 43:
						return errors.New("Bu makinede bir kurulum zaten var veya devam ediyor.")
					case 44:
						return errors.New("Hedefte systemd ajanın CA sertifikası yolunu yükleyemedi. systemd sürümünü ve servis ayarlarını kontrol edin.")
					case 45:
						return errors.New("Hedefteki ajan ayarları, merkez adresi veya ajan anahtarı bu kayıtla eşleşmedi. Dosyalar değiştirilmedi.")
					case 46:
						return errors.New("Standart Logscope hesabı veya dosya sahipliği doğrulanamadı. Özel servis ayarlarını kontrol edin.")
					case 47:
						return errors.New("Çalışan ajan veya servis dosyası bulunamadı. Ajanı onar seçeneğini kullanın.")
					case 48:
						return errors.New("Bakım tamamlanamadı. Önceki dosyalar ve servis durumu geri yüklendi.")
					case 49:
						return errors.New("Önceki duruma dönüş doğrulanamadı. Makinede logscope-agent servisini ve özel yedek dizinini kontrol edin.")
					case 50:
						return errors.New("Docker CLI, docker grubu ve /var/run/docker.sock gerekli. İzinler değiştirilmedi.")
					case 52:
						return errors.New("Hedefte Python 3, kubectl ve yerel kubeadm yönetici ayarı (/etc/kubernetes/admin.conf) gerekli.")
					case 53:
						return errors.New("Kubernetes erişimi için önce Ajanı güncelle işlemini tamamlayın.")
					case 54:
						return errors.New("Namespace bulunamadı, kullanıma açık değil veya Kubernetes API’ye ulaşılamıyor. Adı ve küme durumunu kontrol edin.")
					case 55:
						return errors.New("Mevcut Kubernetes ayarı, dosya sahipliği veya küme kimliği eşleşmedi. Özel ayarlar korunuyor.")
					case 56:
						return errors.New("Kubernetes okuma izni veya belirteç yenilemesi doğrulanamadı. Hedefte API ve RBAC izinlerini kontrol edin.")
					case 57:
						return errors.New("Kubernetes ayarlarının temizliği tamamlanamadı. Hedefte Logscope erişimini ve yenileme hizmetini kontrol edin.")
					case 58:
						return errors.New("Ajan imzası doğrulanamadı. Paketi, hedefteki /etc/logscope/agent-signing.pub dosyasını ve OpenSSL sürümünü kontrol edin.")
					case 51:
						return errors.New("NVIDIA aygıtlarını ve NVML ya da nvidia-smi kurulumunu kontrol edin. İzinler değiştirilmedi.")
					}
					return errors.New("Kurulum tamamlanamadı. Hedefteki systemd durumunu ve kurulum izinlerini kontrol edin.")
				}
				return ErrUncertain
			}
			return nil
		}
	}
}

// If the connection disappeared after transfer, never revoke a potentially active token.
var ErrUncertain = errors.New("Aktarımdan sonra SSH bağlantısı kesildi.")
