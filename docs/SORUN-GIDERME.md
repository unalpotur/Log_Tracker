# Sorun giderme

[Logscope](../README.md) · [Kurulum](KURULUM.md) · [İşletim](ISLETIM.md) · [Sorun giderme](SORUN-GIDERME.md) · [API](API.md)

## İlk kontroller

### Hesap kurtarma

Girişte `429` alırsanız `Retry-After` kadar bekleyin. Çok sayıda adresten denemeler sürüyorsa yeni bir adresin erişimi tekrar gecikebilir. Önceden başarıyla giriş yaptığınız bir bağlantıyı kullanın. Aynı IP’ye uygulanan sınırlar geçerlidir.

Kurulum yöneticisinin (`admin`) parolası paket kurulumunda `/etc/logscope/server.env` içindeki `LOGSCOPE_PASSWORD` ile yönetilir. Yerel ağ başlatıcısı `.runtime/admin-password` kullanır. Parola kaybolduysa yetkili sunucu yöneticisi ilgili dosyayı güvenli bir düzenleyiciyle güncelleyip merkezi yeniden başlatabilir. Parolayı komut satırına veya destek kaydına yazmayın.

Doğrulama cihazı kaybolduysa önce parolanızla birlikte tek kullanımlık kurtarma kodunu girin. **İkinci adıma ve kurtarma koduna birlikte erişemiyorsanız** hesap sahibinin kimliğini doğrulayın. [Veritabanını ve anahtarı yedekleyin](ISLETIM.md#yedek-ve-anahtar-yenileme). Kısa bir bakım aralığı seçin. Merkez durduğunda panel oturumları kapanır.

Paketin standart systemd kurulumunda aşağıdaki komutlar `admin` hesabı içindir. Kişisel bir hesabı kurtarırken iki seçenekte de aynı kayıtlı kullanıcı adını yazın.

```bash
sudo systemctl stop logscope-server.service
sudo systemd-run --wait --pipe --collect -p DynamicUser=yes -p User=logscope-server \
  -p StateDirectory=logscope -p StateDirectoryMode=0700 -p UMask=0077 \
  /usr/local/bin/logscope-server -db /var/lib/logscope/logscope.db \
  -reset-mfa admin -confirm-reset-mfa admin
sudo systemctl start logscope-server.service
sudo systemctl is-active logscope-server.service
```

Yerel ağ başlatıcısı kullanıyorsanız merkezi durdurduktan sonra proje dizininde veritabanı dosyasının sahibi olarak `./bin/logscope-server -db .runtime/logscope.db -reset-mfa admin -confirm-reset-mfa admin` çalıştırın. Sonucu kontrol edip merkezi aynı ayarlarla tekrar başlatın. Komut mevcut dosyayı tek başına kilitleyemezse veya denetim kaydını yazamazsa değişiklik yapmaz. Veritabanının kilit dosyalarını silmeyin.

Başarılı işlem sadece seçilen hesabın ikinci adımını kaldırır. Parola değişmez. Mevcut parolayla giriş yapıp [iki adımlı doğrulamayı yeniden kurun](KURULUM.md#iki-adımlı-giriş) ve denetim günlüğündeki `session.mfa` olayını kontrol edin. Bildirim anahtarı kaybolduysa kanallar için ayrıca korumalı yedeği geri yükleyin.

### Ajan kuruldu, envanter bekleniyor

Ajan kaydını koruyun. Hedef Linux makinesinde son servis olaylarını, saat eşitlemesini ve merkezle HTTPS bağlantısını kontrol edin. Çıktıyı paylaşmadan önce makine adlarını ve kimlik bilgilerini temizleyin. Örnekteki adresi kendi merkezinizle değiştirin.

```bash
sudo systemctl is-active logscope-agent
sudo journalctl -u logscope-agent --since '15 minutes ago' --no-pager
timedatectl status
curl --fail --show-error https://logs.example.com:8443/healthz
```

Özel CA kullanıyorsanız `curl` komutuna `--cacert /tam/yol/rootCA.pem` ekleyin. Sağlık yanıtı ajanın yetkisini sınamaz. Panelde son bağlantı zamanının ilerlediğini ve servis listesinin geldiğini doğrulayın. SSH anahtarının parmak izi değiştiyse sunucu kimliğini güvenilir bir kanaldan tekrar kontrol edin.

### Kubernetes sekmesi veya Pod logları boş

Ajanı güncelleyin ve **Ajanı yönet** bölümünde [tek namespace erişimini](KUBERNETES.md#panelden-erişim) denetleyin. Liste görünüyorsa ilgili kaynağın **Takip et** seçimini kontrol edin. Envanter tek başına log takibini başlatmaz. Takip başladıktan sonra yeni bir uygulama logu oluştuğunda ajan ve kaynak filtresiyle arşivi kontrol edin. Küme yöneticisi dosyasını ajana kopyalamayın.

### Bildirim ulaşmıyor

**Bildirimler** ekranında hedefin açık olduğunu, yönlendirme önizlemesini ve bakım zamanını kontrol edin. Kanal testi gerçek alıcıya mesaj gönderir. Teslim geçmişinde Telegram bekleme süresi varsa yeniden gönderim zamanını izleyin. Yedekten sonra kanal kilitliyse [ayrı saklanan anahtarı](ISLETIM.md#yedek-ve-anahtar-yenileme) kontrol edin.

### Merkez yanıt vermiyor

Paket kurulumunda `sudo systemctl status logscope-server` ve `sudo journalctl -u logscope-server -n 60` ile başlayın. `df -h /var/lib/logscope` ile boş alanı kontrol edin. Veritabanı ve WAL dosyalarını elle silmeyin. Başka makinedeki [sağlık denetleyicisini](ISLETIM.md#merkezi-başka-makineden-izleme) inceleyin.

### Ajan izinleri ve bağlantı

Önce merkezi, ardından **Ajanı güncelle** ile ilgili makineyi güncelleyin. Bu sürümden önce kurulmuş ajanlarda izin durumu bilinmeyebilir. İzin değişiklikleri standart `logscope-agent` servisini yeniden başlatır. Ajan dosyası aynı kalır. Özel izin dosyaları algılanırsa işlem durur.

- **GPU** ölçümü gelmiyorsa makinenin terminalinde `nvidia-smi` çalıştırın. Komut çalışıyor ve ajan aygıtı göremiyorsa **NVIDIA GPU → Aç** seçin. İzin verildiğinde de sürücü hatası yaşanabilir. NVML sürüm uyuşmazlığında `cat /sys/module/nvidia/version` ve `modinfo -F version nvidia` ile çalışan ve diskteki modülleri karşılaştırın. Güncelleme sonrasında eski modül yüklüyse [Ubuntu'nun önerdiği yeniden başlatmayı](https://ubuntu.com/server/docs/how-to/graphics/install-nvidia-drivers/) uygun bir bakım zamanında planlayın. Panel makineyi yeniden başlatmaz.
- **Docker** kapatıldığında konteynerler çalışmaya devam eder. Ajanın konteyner takibi ve sağlık denetimi duraklar. Servis takibi sürer. Docker erişimini yeniden açtığınızda takipler önceki okuma konumundan devam eder. Docker'ın bu arada sildiği loglar geri getirilemez.
- **Ajan anahtarı** makinedeki `/etc/logscope/agent.env` dosyasının `LOGSCOPE_TOKEN` alanıdır. SSH ile yenileme sırasında kopyalamanız gerekmez. Merkez yeni anahtarın yalnızca özetini tutar. Yeni anahtarla geçiş için 10 dakika tanınır. Bağlantı kesilir ve bu süre aşılırsa hedefteki ayarları ve son envanteri kontrol edin. Eşleşme kaybolmuşsa [elle yenileme](ISLETIM.md#yedek-ve-anahtar-yenileme) yolunu kullanın.

### Eski kurulumlarda sertifika hatası

Ubuntu 22.04 üzerinde `systemd 249` ile eski kurulumdaki `%d` ifadesi çözümlenemiyorsa ajan günlüğünde `x509: certificate signed by unknown authority` görülebilir. Önce ajan makinesinde aşağıdaki komutlarla sebebi kontrol edin.

```bash
sudo systemd-analyze verify logscope-agent.service
sudo systemctl show logscope-agent.service -p Environment --value | tr ' ' '\n' | grep '^SSL_CERT_FILE='
```

`ca.conf` için `Failed to resolve specifiers` mesajı alırsanız ve merkezden gelen açık CA sertifikası doğruysa `sudoedit /etc/systemd/system/logscope-agent.service.d/ca.conf` ile yalnızca sertifika yolunu aşağıdaki biçime getirin. `LoadCredential` satırını koruyun.

```ini
[Service]
LoadCredential=agent-ca.pem:/etc/logscope/agent-ca.pem
Environment=SSL_CERT_FILE=/run/credentials/%n/agent-ca.pem
```

`sudo systemctl daemon-reload` ve `sudo systemctl restart logscope-agent.service` çalıştırın. Panelde son bağlantı zamanının yenilendiğini ve servislerin geldiğini doğrulayın. Bu işlem ajan anahtarını veya takip seçimlerini değiştirmez.

### NVIDIA sürücü sağlığı

Önce merkezi, ardından **Ajanlar → makine → Ajanı yönet → Ajanı güncelle** ile ilgili ajanı güncelleyin. Mevcut GPU izni korunur. Faz 12.1 ajanlarının bildirdiği sürüm hataları da alarm açar. Sürüm numaraları ve doğrudan NVML ölçümleri yeni ajanla gelir.

Ajan, her ölçümde `libnvidia-ml.so.1` kütüphanesini ayrı ve kısa ömürlü bir süreçte açar. Belirli bir NVIDIA sürümüne sabitlenmez. Kütüphane veya gereken işlevlerden biri bulunamazsa [nvidia-smi](https://docs.nvidia.com/deploy/nvidia-smi/index.html) ile dener. İki sorgu toplam iki saniyeyle sınırlıdır. Ajan günlükleri okumayı sürdürür. Ajan ikilisi glibc gerektirir. NVIDIA kütüphanesi yalnızca GPU ölçümü sırasında yüklenir.

**Sistem ölçümleri** bölümünde çalışan sürücü, diskteki modül, kurulu NVML sürümü ve ölçüm yöntemi görünür. Ajan `/sys/module/nvidia/version`, `modinfo -F version nvidia` ve sistemdeki `libnvidia-ml.so.1` bağlantısının hedefini kontrol eder. Okunamayan sürümler gösterilmez. Standart systemd koruması `modinfo` erişimini kısıtlayabilir. Bu durumda çalışan sürüm, kurulu NVML ile karşılaştırılır. Ajan geçici bir kütüphaneyle ölçüm alabilse bile sistemdeki sürüm farkı görünür.

**Bakım** uyarısı görünen makineyi açın ve **GPU alarmları** bağlantısıyla geçmişi inceleyin. Diskteki modül ile NVML farklıysa önce paketleri kontrol edin. Güncellemenin ardından eski modül çalışmaya devam ediyorsa [Ubuntu'nun önerdiği yeniden başlatmayı](https://ubuntu.com/server/docs/how-to/graphics/install-nvidia-drivers/) planlayın. Öncesinde GPU kullanan işleri ve konteynerlerin yeniden başlatma ayarlarını gözden geçirin. Logscope sürücü kurmaz ve makineyi yeniden başlatmaz.

**Mevcut ajanda NVIDIA erişimi** — `nvidia-smi` ile kartların göründüğünü kontrol edin. Yeni paketin dizininden aşağıdaki betikle izin listesini inceleyin. [systemd aygıt kuralları](https://man7.org/linux/man-pages/man5/systemd.resource-control.5.html) ile yalnızca `/dev/nvidiactl` ve mevcut numaralı NVIDIA kartlarına okuma/yazma izni verilir. Ajan yalnızca ölçüm sorgular. `PrivateDevices=yes` korunur. Yeni kart eklendiğinde listeyi yeniden kontrol edin.

```bash
./install-agent.sh --print-nvidia-config
```

Listelenen aygıtlara izin vermek için aşağıdaki komutları çalıştırın. Çıktı boşsa veya önceden oluşturulmuş bir `nvidia.conf` varsa işlem durur.

```bash
(
  set -eu
  config=$(./install-agent.sh --print-nvidia-config)
  test -n "$config"
  dir=/etc/systemd/system/logscope-agent.service.d
  sudo install -d -m 0755 "$dir"
  sudo test ! -e "$dir/nvidia.conf"
  printf '%s\n' "$config" | sudo tee "$dir/nvidia.conf" >/dev/null
  sudo systemctl daemon-reload
  sudo systemctl restart logscope-agent
  sudo systemctl is-active logscope-agent
)
```

Son olarak panelde **GPU** satırında kartı ve güncel ölçüm zamanını doğrulayın. GPU erişimi için Docker izni gerekmez.
