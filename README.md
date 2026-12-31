# Logscope

Logscope, Linux makinelerindeki **seçili systemd servislerinin, Docker konteynerlerinin ve [Kubernetes kaynaklarının](#kubernetes-takibi)** yeni loglarını tek sunucuda toplar. Operatör web panelinden bir ajana girer, kaynak satırında **Takip et** seçer ve logları merkezi arşivde arar. Panel hata ve kritik kayıtların yanı sıra ajan bağlantısı kesildiğinde veya takip edilen kaynak durduğunda alarm açar. Kaynak başına hata eşiği tanımlanabilir. Telegram, e-posta ve webhook bildirimlerini [müşteri grubuna, ajana veya kaynağa göre yönlendirebilirsiniz](#bildirim-yönlendirme). [Planlı bakım](#planlı-bakım) sırasında seçtiğiniz makinenin veya kaynağın bildirimlerini geçici olarak bekletebilirsiniz.

**Ajanlar → Sistem ölçümleri** ekranında CPU, RAM, disk ve NVIDIA GPU kullanımını makineler arasında karşılaştırabilirsiniz. Bir makineyi açarak son 24 saatin grafiğini ve ölçüm tablosunu inceleyebilirsiniz.

Bir alarmı veya log satırını açıp **Analiz et** seçerek [olası nedeni ve önerilen adımları](#hata-analizi) görebilirsiniz. Alarm kuralları modeli çalıştırmaz. İsteğe bağlı model, merkezde ilk analiz veya deneme isteğinde yüklenir ve 90 saniye kullanılmazsa bellekten çıkar.

[Erişim yönetimi](#kullanıcılar-ve-müşteri-grupları) ile her kullanıcıya kendi hesabını verin. Operatörler ve izleyiciler yalnızca sorumlu oldukları müşteri gruplarındaki ajanları görür. Yöneticiler panelde yapılan değişiklikleri [denetim günlüğünde](#denetim-günlüğü) inceleyebilir.

**İlk sürüm** — Linux amd64 ve arm64. Merkezde Go API, gömülü React paneli ve yerel diskte SQLite bulunur. **Ajan kur** ekranından IP, kullanıcı adı ve SSH parolası veya özel anahtarla tek bir Linux makinesine kurulum yapabilirsiniz. Merkez kurulumdan sonra SSH bağlantısını kapatır. Takip için ajan kendi HTTPS bağlantısını açar. Ajan gelen bağlantılar için port açmaz. Merkeze ulaşamadığında seçili kaynakları [yerel log kuyruğuna](#yerel-log-kuyruğu) yazabilir.

[Geliştirme fazları](PLAN.md) · [API ve örnek istekler](docs/API.md) · [Pilot kontrol listesi](docs/PILOT.md)

![Örnek verilerle Logscope genel bakış ekranı](docs/overview.png)

## 1. Paketi açma ve deneme

Hazır paketi ve yanındaki doğrulama dosyasını aynı dizine koyun. Aşağıdaki komutları Bash ile çalıştırın.

```bash
case "$(uname -m)" in
  x86_64) arch=amd64 ;;
  aarch64) arch=arm64 ;;
  *) echo "Bu mimari için paket bulunmuyor" >&2; exit 1 ;;
esac
sha256sum -c "logscope-linux-$arch.tar.gz.sha256" &&
tar -xzf "logscope-linux-$arch.tar.gz" &&
cd "logscope-linux-$arch"
```

Sadece arayüzü görmek için açılan dizinde çalıştırın.

```bash
./logscope-server -demo
```

[127.0.0.1:8080](http://127.0.0.1:8080) adresini açın. Varsayılan demo yalnızca bu makineden erişilebilir. Denemeyi `Ctrl+C` ile kapatın.

Demoyu tüm IPv4 arayüzlerinde paylaşmak için aşağıdaki komutu kullanın.

```bash
./logscope-server -demo -addr 0.0.0.0:17851
```

Aynı ağdaki cihazlardan `http://SUNUCU_IP:17851` adresini açın. Demo parolasızdır. Porta erişebilen herkes geçici örnek verileri görüntüleyebilir ve değiştirebilir. Demo gerçek ajan bağlantılarını ve log gönderimlerini kabul etmez. Gerçek verilerle ağ erişiminde HTTPS ve yönetici oturumu gereklidir. Demo komutuna `-public-url https://logs.example.com:8443` eklerseniz **Ajan kur** düğmesinden yönetici paneline geçebilirsiniz. Demoya SSH parolası girmeyin.

## 2. Merkezi sunucu

### Birden çok makineden erişim

Kurulum betikleri systemd 247 veya üzeri, Bash ve standart Linux yönetim araçlarını hedefler. Hazır pakette Go, Node.js veya ayrı bir veritabanı kurulumu gerekmez. Tarayıcı ve ajanların güvendiği, merkez adıyla eşleşen bir TLS sertifika zinciri ve PEM özel anahtar hazırlayın.

```bash
sudo ./install-server.sh --tls /tam/yol/fullchain.pem /tam/yol/privkey.pem
sudo systemctl status logscope-server --no-pager
```

Önce ajanların erişebileceği tam merkez adresini (örneğin `https://logs.example.com:8443`), ardından yönetici parolasını girin. `0.0.0.0` sunucunun dinleme adresidir. Bağlantı adresinde sunucunun IP adresini veya DNS adını kullanın. Parola en az 4 karakter olmalı ve tek tırnak içermemelidir. TLS kurulumunda merkez `0.0.0.0:8443` üzerinde dinler. Erişimi güvenlik duvarında yönetim ağı ve ajan adresleriyle sınırlayın. Örnek panel adresi `https://logs.example.com:8443` yerine kendi DNS adınızı kullanın.

Kurulum sertifikayı ve özel anahtarı `/etc/logscope-tls` dizinine koyar. `logscope-tls` grubunu sadece merkez servisi için ayırın. Yenileme için paketten `sudo ./renew-tls.sh /tam/yol/fullchain.pem /tam/yol/privkey.pem` çalıştırın. Merkez yeni HTTPS bağlantılarında dosyaları 10 saniyede en fazla bir kez kontrol eder. Geçersiz bir çift gelirse çalışan süreç son geçerli çifti korur. Yenilemeden sonra yeni bir bağlantıyla son kullanma tarihini kontrol edin.

Eski `LoadCredential` kurulumunda önce merkez paketini güncelleyin. `sudo ./renew-tls.sh /etc/logscope/chain.pem /etc/logscope/key.pem` ile ilk kopyayı oluşturun. `sudoedit /etc/systemd/system/logscope-server.service.d/tls.conf` ile yalnızca sertifika ve anahtarın iki `LoadCredential` satırını kaldırın. `[Service]` içine `SupplementaryGroups=logscope-tls` ekleyin. `ExecStart` içindeki iki yolu `-tls-cert /etc/logscope-tls/chain.pem -tls-key /etc/logscope-tls/key.pem` yapın. Özel ajan CA ayarlarını koruyun. Bu ilk geçişte `sudo systemctl daemon-reload && sudo systemctl restart logscope-server` çalıştırın. Sonraki sertifika yenilemelerinde yeniden başlatma gerekmez.

Tam alan adlarında HTTPS yanıtı bir yıllık HSTS içerir. Vekil arkasında yalnızca denetlediğiniz vekilleri `LOGSCOPE_TRUSTED_PROXIES` ile virgülle ayrılmış IP veya CIDR olarak belirtin. Vekilde istemci adresini doğru yazdırın. Varsayılan ayarda `X-Forwarded-For` kullanılmaz.

 Özel bir sertifika otoritesi kullanıyorsanız yönetici tarayıcısında bu otoriteye güven tanımlayın. İlk merkez kurulumunda şu biçimi kullanabilirsiniz.

```bash
sudo ./install-server.sh --tls /tam/yol/fullchain.pem /tam/yol/privkey.pem --agent-ca /tam/yol/rootCA.pem
```

`--agent-ca` için OpenSSL ve yalnızca **açık CA sertifikası** içeren PEM dosyası gerekir. Bu dosya SSH kurulumu sırasında hedefteki ajan tarafından kullanılır. Sistem genelindeki güven deposu değişmez. CA özel anahtarını asla göndermeyin. Elle kurduğunuz ajanların merkez sertifikasına güvendiğini ayrıca doğrulayın.

Mevcut bir TLS merkezinde yeni sunucu ikilisini kurduktan sonra `sudoedit /etc/logscope/server.env` ile `LOGSCOPE_PUBLIC_URL=https://logs.example.com:8443` satırını kendi adresinize göre ekleyin. Özel CA kullanıyorsanız `sudo systemctl edit logscope-server` ile aşağıdaki bölümü de ekleyin. Açık sertifikayı belirtilen konuma önceden kopyalayın.

```ini
[Service]
LoadCredential=agent-ca.pem:/etc/logscope/server-agent-ca.pem
Environment=LOGSCOPE_AGENT_CA=/run/credentials/%n/agent-ca.pem
```

Değişiklik sonrası `sudo systemctl restart logscope-server` çalıştırın. Mevcut bağlantılar yeniden kurulur, yönetici tekrar giriş yapar. Yeni ajanlara yüklenen CA dosyası `/etc/logscope/agent-ca.pem` konumundadır.

### Aynı makinede yerel kullanım

Ağdan erişim gerekmiyorsa TLS parametreleri olmadan kurabilirsiniz.

```bash
sudo ./install-server.sh
curl --fail http://127.0.0.1:8080/healthz
```

Bu modda sadece aynı makinedeki tarayıcı ve ajanlar bağlanır. İki kurulum yolundan birini seçin. Betikler mevcut kurulum dosyalarının üzerine yazmaz.

### Kullanıcılar ve müşteri grupları

Kurulum yöneticisinin kullanıcı adı `admin`. Mevcut merkez parolanız geçerlidir. **Genel bakış** veya **Ajanlar** sayfasında **Erişim yönetimi** seçin. Küçük ekranda iki kişi simgesini kullanın. Doğrudan bağlantı için panel adresinin sonuna `/#access` ekleyin. Paylaşılan demoda hesap işlemleri kapalıdır.

1. **Grup ekle** ile müşteriye bir ad verin, o müşterinin makinelerini seçin ve **Grup oluştur** düğmesine basın. Mevcut ve yeni ajanlar bir gruba atanıncaya kadar yalnızca yöneticilere görünür.
2. **Kullanıcı ekle** ile kullanıcı adı, en az 4 karakterlik kişisel parola ve rol belirleyin. İlk seçim **İzleyici** olur. Birden çok grup seçebilirsiniz. Grup seçmezseniz izleyici ve operatör hiç ajan göremez.
3. Ayrı bir tarayıcı profilinde kullanıcıyla giriş yapın. Beklenen ajanları, toplamları ve logları kontrol edin. Kişisel parolayı değiştirmek için üst çubuktan **Hesabım → Parolamı değiştir** yolunu izleyin.

| Rol | Erişim |
|---|---|
| İzleyici | Gruplarındaki ajanları, servisleri, konteynerleri, ölçümleri, arşivi, canlı logları ve alarmları okur. |
| Operatör | İzleyici erişimine ek olarak kendi gruplarında takip ve alarm kurallarını değiştirir, kayıtları analiz eder ve log alarmlarını çözer. |
| Yönetici | Tüm ajanlara ve müşteri gruplarına erişir. Hesapları, kurulumları, anahtarları, bakım işlemlerini, bildirimleri, model ayarlarını ve veri korumayı yönetir. |

**Grup değişikliği geçmişi de etkiler.** Bir ajan aynı anda yalnızca bir gruptadır. Başka bir müşteriye taşımak için önce eski gruptan çıkarıp kaydedin. Yeni gruptakiler bu ajanın saklanan eski kayıtlarını da görebilir. Önceki müşterinin kayıtları paylaşılmamalıysa yeni bir ajan kimliği kullanın. Gruba bağlı [bildirim kuralları](#bildirim-yönlendirme) güncel üyeliği kullanır. Doğrudan ajan veya kaynak seçen kurallar aynı kaydı takip eder. Bir ajanı taşımadan önce kanal kapsamlarını kontrol edin.

Kalem simgesinden rol, grup üyeliği ve parola değiştirilebilir. **Hesap etkin** işaretini kaldırmak girişi kapatır. Kullanıcı düzenlendiğinde o kullanıcının, ajan atamaları değiştiğinde ilgili grup üyelerinin oturumları ve canlı akışları kapanır. Yalnızca devre dışı kullanıcılar ve üyesi ya da ajanı olmayan gruplar silinebilir. Kendi yetkinizi panelden değiştiremezsiniz.

**Yükseltme** için merkez veritabanını ve bildirim anahtarını yedekleyin. Yalnızca merkez sunucuyu güncellemeniz yeterlidir. İlk açılışta erişim ve denetim tabloları eklenir. Kurulum yöneticisi `LOGSCOPE_PASSWORD` ile çalışır ve panelden silinemez. Diğer hesaplar, [Argon2id ile türetilen parola özetleri](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html) ve üyelikleriyle birlikte SQLite yedeğine dahildir. Eski bir yedeğe döndüğünüzde erişim izinlerini ve devre dışı hesapları tekrar kontrol edin.

![Örnek hesaplarla müşteri grupları, grupsuz ajanlar ve kullanıcı yetkileri](docs/access.png)

### İki adımlı giriş

**Hesabım → İki adımlı doğrulama** ekranında parolanızı doğrulayın. Anahtarı doğrulama uygulamasına zamana dayalı hesap olarak ekleyin. Beş dakika içinde altı haneli kodla onaylayın. Tek kullanımlık kurtarma kodunu ayrı, güvenli bir yere kaydedin. Telefon kaybolursa giriş sırasında parola ile birlikte bu kodu girin. Kurtarma doğrulamayı kapatır. Yeniden kurulum yapın. Doğrulama ayarı değişince diğer oturumlar kapanır. Sistem saatlerinin eşit olduğundan emin olun.

Kullanıcı başına altıncı başarısız denemeden itibaren bekleme süresi 15 saniyeden başlayıp 16 dakikaya kadar çıkar. IP başına dakikada sekiz başarısız giriş sınırı da geçerlidir.

### Denetim günlüğü

Yönetici hesabıyla **Erişim yönetimi → Denetim günlüğü** yolunu izleyin veya panelde `/#audit` adresini açın. Telefonda erişim sayfasındaki saat simgesine dokunun. Kullanıcı, hedef adı veya bağlantı IP’siyle arayın. İşlem türü, sonuç ve tarih aralığını birlikte seçebilirsiniz. Bir satırı açtığınızda kullanıcının işlem anındaki rolünü, ilgili kayıt numaralarını ve varsa değişiklik özetini görürsünüz.

- **Oturum ve yetki** kayıtları başarılı girişleri, hatalı parola veya hesapla yapılan denemeleri, açık oturumdan çıkışları, parola değişikliklerini ve yetki retlerini gösterir. Başarısız girişte kullanıcı adı kaydedilmez. IP, merkeze doğrudan bağlanan istemcinin veya ters vekilin adresidir.
- **Yönetim** kayıtları hesap ve müşteri grubu değişikliklerini, ajan kaydını, anahtar yenilemeyi, takip ve alarm ayarlarını, elle alarm çözümünü, bildirim kanallarını ve yönlendirmeyi, yerel model seçimini ve veri koruma işlemlerini kapsar. Bildirim denemesinde başarı, isteğin sıraya alındığını gösterir. Teslim durumunu **Bildirimler** ekranında kontrol edin.
- **Kurulum ve bakım** sırasında sonuç önce **Sürüyor** görünür. **Doğrulanamadı** veya **Yarıda kaldı** sonucunda işlemi tekrarlamadan önce hedefteki servisi kontrol edin.

Günlük, merkez güncellendiği andan itibaren oluşur. Eski işlemler sonradan eklenmez. Parolalar, oturum çerezleri, ajan anahtarları, kanal adresleri, kural metinleri ve log içerikleri günlüğe kopyalanmaz. Kullanıcı, grup, ajan ve kaynak adları göründüğü için bu alanlarda gizli bilgi kullanmayın.

**Saklama** — Kayıtlar merkezi SQLite yedeğine dahildir. Hesap silmek veya log arşivini temizlemek bu geçmişi silmez. Otomatik süre sınırı yoktur. Panel ve API salt okunur erişim sağlar. Veritabanı dosyasına yazma yetkisi olan biri geçmişi değiştirebilir. Yedeklerin erişimini sınırlandırın ve disk kullanımını izleyin. Paylaşılan demoda günlük kapalıdır.

![Örnek işlem geçmişinde kaynak takibi, kullanıcı ve grup değişiklikleri ile yetki reddi](docs/audit.png)

## 3. Linux ajanını bağlama

### Panelden SSH ile kurulum

![Linux ajanı için SSH bağlantısı ve isteğe bağlı Docker ve NVIDIA erişimi](docs/ssh-install.png)

Hedefte Linux amd64 veya arm64, glibc (`libdl.so.2` dahil), systemd, journald, SSH ile parola veya özel anahtar girişi, Bash, tar, flock, useradd ve `systemd-journal` grubu gerekir. Merkez hedefin SSH portuna, hedef de merkezin HTTPS portuna erişebilmelidir. SSH hesabı root olmalı veya aynı parolayla ya da parolasız olarak terminal gerektirmeden [sudo](https://manpages.debian.org/trixie/sudo/sudo.8.en.html) çalıştırabilmelidir. Etkileşimli ikinci faktör gerektiren SSH sunucuları için elle kurulum yolunu kullanın.

1. HTTPS yönetici panelinde **Ajan kur** seçin. Hedef IP adresini, SSH portunu (varsayılan `22`), kullanıcı adını ve SSH giriş yöntemini seçin. Parola kullanıyorsanız SSH parolanızı girin. **Özel anahtar** ile OpenSSH veya PEM dosyasını seçin (en fazla 32 KiB). Gerekirse anahtarın açılış parolasını ve sudo parolasını ayrı alanlara girin. **Merkez API** adresini kontrol edin.
2. **Docker konteynerlerini de getir** için Docker CLI, standart soket ve `docker` grubu gerekir. Bu seçenek ajana root düzeyinde yetki verir. NVIDIA sürücüsü ve NVML ya da `nvidia-smi` kuruluysa **NVIDIA GPU ölçümlerini etkinleştir** seçeneğiyle GPU aygıtlarına erişim verebilirsiniz. İki izin birbirinden bağımsızdır ve varsayılan olarak kapalıdır. CPU, RAM ve disk ölçümleri otomatik başlar.
3. **SSH kimliğini al** ile yalnızca IP ve port merkeze gönderilir. Gösterilen SHA-256 parmak izini güvenilir bir kanaldan doğrulayın. Örneğin hedef sistemin konsolunda aşağıdaki komutla kayıtlı sunucu anahtarlarını listeleyin.
4. Eşleşiyorsa **Doğrula ve kur** seçin. Merkez [sunucu anahtarını](https://pkg.go.dev/golang.org/x/crypto/ssh#HostKeyCallback) tekrar kontrol eder. Anahtar değiştiyse SSH kimlik doğrulamasından önce durur. Özel anahtar yalnızca onay adımında HTTPS ile merkeze iletilir ve bellekte kullanılır. Merkez anahtarı, anahtar parolasını ve sudo parolasını kaydetmez. Vekil katmanında istek gövdelerini kaydetmeyin. Merkez SSH parolasını veritabanına veya uygulama günlüklerine yazmaz.
5. Merkez mimariye uygun ajanı kendi paketinden aktarır, hedefin HTTPS erişimini sınar ve `logscope-agent.service` birimini etkinleştirir. IP adresini ajan adı olarak kullanır. Aynı makinedeki mevcut kurulumu değiştirmez.
6. Servisler merkeze gelince ajan ekranı otomatik açılır. **Servisler** veya **Docker** sekmesinde ilgili kaynağın yanındaki **Takip et** düğmesine basın. Yeni kayıtlar **Log arşivi** bölümünde, hatalar **Alarmlar** bölümünde görünür.

```bash
for key in /etc/ssh/ssh_host_*_key.pub; do
  ssh-keygen -l -E sha256 -f "$key"
done
```

Ajan oturum açamayan ayrı bir `logscope-agent` sistem hesabıyla çalışır. SSH parolası yerine sonraki bağlantılarda yalnızca makineye ait bir ajan anahtarı kullanır. Anahtar hedefte `/etc/logscope/agent.env` içinde, merkezde özet olarak tutulur. Paneli kapatsanız da başlatılmış kurulum sürer. Kurulum sonrası yaklaşık 40 saniyede servis listesi gelmezse **Envanter bekleniyor** görünür. Panel otomatik yenileniyorsa ilk servis listesi geldiğinde bekleme penceresi kapanır ve doğru ajan açılır. Durumu **Ajanlar** ekranından ve aşağıdaki komutlarla da kontrol edebilirsiniz.

### Ajan yönetimi

HTTPS panelinde **Ajanlar → makine → Ajanı yönet** yolunu açın. Son envanter zamanını, bildirilen paket özetini ve son on bakım işlemini buradan görebilirsiniz. Eski ajanlar ilk güncellemeye kadar sürüm bilgisi göndermez. Merkezi yükseltmek mevcut ajanları kendiliğinden güncellemez.

![Test makinesinde ajan izinleri ve örnek NVIDIA sürüm uyuşmazlığı](docs/maintenance.png)

| İşlem | Etkisi |
|---|---|
| **Ajanı güncelle** | Çalışan ajanın ikili dosyasını merkezdeki Linux paketinden değiştirip servisi yeniden başlatır. Eski birimlerde yerel log kuyruğu için `queue.conf` ekler. Paket mevcut sürümle aynıysa da işlem yapılabilir. |
| **Ajanı onar** | Eksik veya durmuş servis için ajan dosyasını, standart systemd birimini ve merkezde tanımlıysa CA sertifikasını geri yükler. Servisi etkinleştirip başlatır. Özel birim değişikliklerini önceden yedekleyin. |
| **NVIDIA GPU → Aç / Kapat** | Ajanın NVIDIA aygıtlarına erişimini değiştirir. Sürücüleri ve GPU kullanan diğer uygulamaları değiştirmez. |
| **Docker → Aç / Kapat** | Ajanın Docker grubuna erişimini ve konteyner keşfini birlikte değiştirir. Açma işlemi root düzeyinde yetki verdiğinden ajan adıyla onay ister. |
| **Kubernetes → Aç / Kapat** | Yerel kubeadm kümesinde tek bir namespace için salt okunur hesap oluşturur, kısa ömürlü erişim belirtecini yeniler. Kapatırken panelin oluşturduğu izinleri geri alır. |
| **SSH ile anahtarı yenile** | Makine adıyla onaydan sonra yeni anahtarı hedefe yazar. Yeni anahtarla ilk geçerli servis listesi kaydedilince eski anahtar iptal edilir. |
| **Ajanı kaldır** | Ajan adını yazıp onayladığınızda makinedeki Logscope ajan servisini, yönetilen dosyaları ve ajan sistem hesabını kaldırır. Merkez takibi durdurur ve anahtarı iptal eder. |
| **Yalnızca merkezden çıkar** | Çevrimdışı veya henüz bağlanmamış ajanlarda adla onay ister. Takibi durdurur ve anahtarı iptal eder. SSH bağlantısı açmaz. Hedefte servis ve dosyalar kalır. |

SSH kullanan işlemlerde [kurulumdaki](#panelden-ssh-ile-kurulum) kimlik kontrolünü tekrarlayın. Yeni kurulumlarda IP, port ve SSH parmak izi saklanır. Eski kayıtlarda IP biçimindeki ajan adı kullanılır veya adresi siz girersiniz. İlk başarılı bakımda bağlantı bilgileri sabitlenir. Kullanıcı adı ve SSH parolası saklanmaz. Kayıtlı parmak izi değişirse işlem durur.

Makinedeki standart `logscope-agent` hesabı ve root tarafından korunan `/etc/logscope/agent.env` gerekir. Merkez adresi ve ajan anahtarı doğrulanamazsa dosyalara dokunulmaz. Anahtar kaybolduysa [anahtarı yenileyin](#yedek-ve-anahtar-yenileme) ve hedefteki ayarı düzeltin. Onarım Docker veya NVIDIA için yeni bir izin istemez. Mevcut Docker seçimi açıksa eksik Docker grup ayarını geri kurar.

Güncelleme ve onarım mevcut kaynak seçimlerini ve okuma konumunu korur. Servis yeniden başlatılamazsa önceki dosyalara dönüş denenir. Yeni süreç beklenen sürümle servis listesini yaklaşık 40 saniye içinde göndermezse **Doğrulanamadı** görünür. Bu durumda hedefte `sudo systemctl status logscope-agent` ve `sudo journalctl -u logscope-agent -n 50` ile durumu kontrol edin. Pencereyi kapatmak işlemi iptal etmez.

Kaldırılan kayıtları **Ajanlar → Bağlantı durumu → Kaldırılanlar** filtresinden açabilirsiniz. Geçmiş loglar ve ölçümler kendi saklama sürelerine tabidir. Açık log alarmları korunur. Sağlık alarmları takip durduruldu olarak kapatılır. Aynı adla yeni kurulum ayrı bir kayıt ve anahtar oluşturur. İzlenecek kaynakları yeniden seçin.

#### İzinleri ve bağlantıyı kontrol etme

Önce merkezi, ardından **Ajanı güncelle** ile ilgili makineyi güncelleyin. Bu sürümden önce kurulmuş ajanlarda izin durumu bilinmeyebilir. İzin değişiklikleri standart `logscope-agent` servisini yeniden başlatır. Ajan dosyası aynı kalır. Özel izin dosyaları algılanırsa işlem durur.

- **GPU** ölçümü gelmiyorsa makinenin terminalinde `nvidia-smi` çalıştırın. Komut çalışıyor ve ajan aygıtı göremiyorsa **NVIDIA GPU → Aç** seçin. İzin verildiğinde de sürücü hatası yaşanabilir. NVML sürüm uyuşmazlığında `cat /sys/module/nvidia/version` ve `modinfo -F version nvidia` ile çalışan ve diskteki modülleri karşılaştırın. Güncelleme sonrasında eski modül yüklüyse [Ubuntu'nun önerdiği yeniden başlatmayı](https://ubuntu.com/server/docs/how-to/graphics/install-nvidia-drivers/) uygun bir bakım zamanında planlayın. Panel makineyi yeniden başlatmaz.
- **Docker** kapatıldığında konteynerler çalışmaya devam eder. Ajanın konteyner takibi ve sağlık denetimi duraklar. Servis takibi sürer. Docker erişimini yeniden açtığınızda takipler önceki okuma konumundan devam eder. Docker'ın bu arada sildiği loglar geri getirilemez.
- **Ajan anahtarı** makinedeki `/etc/logscope/agent.env` dosyasının `LOGSCOPE_TOKEN` alanıdır. SSH ile yenileme sırasında kopyalamanız gerekmez. Merkez yeni anahtarın yalnızca özetini tutar. Yeni anahtarla geçiş için 10 dakika tanınır. Bağlantı kesilir ve bu süre aşılırsa hedefteki ayarları ve son envanteri kontrol edin. Eşleşme kaybolmuşsa [elle yenileme](#yedek-ve-anahtar-yenileme) yolunu kullanın.

### Elle kurulum

1. Yönetici parolasıyla panele girin. **Ajan kur → Elle kurulum** yolunu izleyip makineye benzersiz bir ad verin. Yalnızca yerel HTTP kullanımında veya merkez adresi tanımsızsa anahtar ekranı doğrudan açılır.
2. Bir kez gösterilen anahtarı alın. Aynı anahtarı iki makinede kullanmayın. Ajan bağlanana kadar **Bekliyor** görünür.
3. Ajan makinesinde paketi açın. Aşağıdaki iki kurulumdan birini uygulayın. İstendiğinde merkez adresini ve anahtarı girin.

Yalnızca systemd servisleri için şu komutu kullanın.

```bash
sudo ./install-agent.sh
```

Servislerle birlikte Docker izlenecekse aşağıdaki komutu kullanın. Docker CLI, `docker` grubu ve `/var/run/docker.sock` gerekir.

```bash
sudo ./install-agent.sh --docker
```

Yeni kurulumda NVIDIA ölçümleri için `sudo ./install-agent.sh --nvidia` kullanın. İki seçenek birlikte verilebilir. Mevcut ajanlarda [sistem ölçümleri](#sistem-ölçümleri) bölümündeki yükseltme adımlarını izleyin.

**Yetki sınırı** — Ajan `systemd-journal` grubuyla günlükleri okuyabilir. `--docker` seçeneği ajana Docker grubunu da verir. [Docker belgelerine göre](https://docs.docker.com/engine/install/linux-postinstall/) bu grup standart kurulumda root düzeyinde yetkilidir. Ajan yalnızca envanter ve log komutları kullanır. Soketin verdiği yetki daha geniştir. Docker erişimini yalnızca buna izin verilen makinelerde etkinleştirin.

Bağlantıyı kontrol edin.

```bash
sudo systemctl status logscope-agent --no-pager
sudo journalctl -u logscope-agent -n 30 --no-pager
```

Ajanın durumunu panelde doğrulayın. Sistem servisinin çalışıyor görünmesi tek başına API bağlantısını kanıtlamaz. Ajan yaklaşık beş saniye arayla eşitleme yapar. 60 saniye haber alınmazsa panel son envanteri **Çevrimdışı** olarak gösterir.

### Yerel log kuyruğu

**Önce merkezi güncelleyin.** Yeni systemd kurulumlarında kuyruk varsayılan olarak açıktır. Mevcut makinelerde **Ajanlar → makine → Ajanı yönet → Ajanı güncelle** seçin. Merkezi güncellemek uzak ajanların dosyalarını değiştirmez. Eski sürümler takip etmeyi sürdürür, panel bunlar için kuyruk bilgisi gelmediğini belirtir.

Ajan son başarılı eşitlemede seçilen ve hâlâ yerel envanterde bulunan kaynakları okur. Ağ kesilse veya merkez geçici hata verse bile her paketi yerel diske kaydeder. Yeniden başlayınca aynı dizinden devam eder. Ajan kimliği reddedilirse yeni yetkili eşitlemeye kadar okuma durur. **Log alarmları ve bildirimler merkezde, kayıtlar ulaştığında değerlendirilir.** Sistem ölçümleri bu kuyruğa girmez.

![Ajan ayrıntısında bekleyen kayıtlar, kullanılan alan ve son bildirim](docs/agent-queue.png)

- Ajan ayrıntısında **Yerel log kuyruğu** satırı bekleyen kayıt ve paket sayısını, kullanılan alanı, en eski paketin zamanını ve son bildirim zamanını gösterir. Sayılar eşitleme başında ölçülür. Bağlantı yokken merkezde son bilinen değer kalır. Boş okuma aralıkları da birer paket olabilir.
- Varsayılan sınır ajan başına **128 MiB** şifreli paket verisidir. SQLite dosyaları ve işlem günlükleri için ayrıca boş yer gerekir. Paket sığmazsa onaysız veriler silinmez. Yer açılınca okuma son tamamlanan aralıktan devam eder. Ajanın henüz okuyamadığı satırlar bu sırada kaynaktan silinirse kurtarılamaz.
- Aktarım kaynak başına sıralıdır. Sunucu onayı kaybolursa tekrar gönderilen kayıtların kimliği kontrol edilir. Servis loglarında son journald imleci bulunamazsa ajan zaman aralığına döner. Aynı isimli veya aynı Compose servisine ait yeni konteynere geçmeden önce önceki konteynerin bekleyen paketleri aktarılır.
- **Takibi bırak** seçeneği sunucudaki takibi derhal kapatır. Ajan yeni listeyi aldığında o takibin gönderilmemiş paketlerini temizler. Tekrar başlatılan takibe eski paketler eklenmez. Veriyi korumak için kapatmadan önce aktarımın bitmesini bekleyin.
- Paketler merkezde maskelenmeden önce `/var/lib/logscope-agent/queue` altında AES-256-GCM ile şifrelenir. `queue.db` ve `queue.key` aynı makinede, `0700` dizinde `0600` izinle tutulur. İkisini de okuyabilen bir kullanıcı özgün kayıtlara erişebilir. Dizini başka ajana taşımayın veya çalışırken anahtarı silmeyin. Panelden ajan kaldırıldığında yerel dizin `/var/lib/logscope-agent-removed.XXXXXXXX/state` altına alınır. Yalnızca root erişebilir. Bekleyen verinin saklama süresini ayrıca yönetin.

- Yeni ajan, merkezle arasındaki saat farkı bir dakikayı aştığında panelde uyarı verir. Zaman eşitlemesini kontrol edin.
- Merkez aynı kaydı üç kez geçersiz olarak işaretlerse ajan yalnızca bu kaydı `queue.db` içindeki `rejected` tablosunda şifreli tutar. Kuyruk özeti sayıyı ve son kaynak numarasını gösterir. Kalan kayıtlar merkez onayından sonra ilerler. Ağ, saat, izin ve tanımsız HTTP hataları kayıt ayırmaz. Bu alan kuyruk limitini veya 64 MiB’ı aşamaz ve en çok 4.096 kayıt tutar. Dolarsa kaynak bekler. Ayrılan kayıtlar kendiliğinden tekrar gönderilmez.

**Elle yükseltme** için paketle gelen yeni `logscope-agent` ikili dosyasını ve `logscope-agent.service` birimini birlikte kurun. Özel birimlerinizi önce yedekleyin. Mevcut CA, Docker ve NVIDIA ek ayarlarını koruyun.

```bash
sudo install -m 0755 ./logscope-agent /usr/local/bin/logscope-agent
sudo install -m 0644 ./logscope-agent.service /etc/systemd/system/logscope-agent.service
sudo systemctl daemon-reload
sudo systemctl restart logscope-agent
```

systemd dışında başlatırken ajana özel mutlak yolu `-queue-dir` veya `LOGSCOPE_QUEUE_DIR` ile verin. Dizin belirtilmezse doğrudan aktarım çalışır. Boyut için `-queue-mib` seçeneği 8–4096 arasında tam sayı kabul eder. Örneğin `./logscope-agent -queue-dir "$HOME/.local/state/logscope" -queue-mib 256` komutu mevcut `LOGSCOPE_SERVER` ve `LOGSCOPE_TOKEN` ile çalışır.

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

## 4. Günlük kullanım

| İşlem | Panelde izlenecek yol |
|---|---|
| İzlemeye başlama | **Ajanlar → makine → Servisler / Docker / Kubernetes → Takip et** |
| Makine yükünü inceleme | **Ajanlar → Sistem ölçümleri** ile karşılaştırın. Makineyi açıp **CPU**, **RAM**, **Disk** veya **GPU** seçin. |
| Docker takibini ayarlama | **Ajanlar → makine → Docker** bölümünde konteyner adına tıklayın. Takip biçimini ve kimlik değişikliklerini görebilirsiniz. |
| İzlemeyi bitirme | Kaynak satırından **Takibi bırak**. Servis ve konteyner çalışmaya devam eder, merkezdeki geçmiş korunur. |
| Arşivde arama | **Log arşivi** son 24 saati açar. **Dönem → Tarih seç** ile yerel tarih ve saatleri girin. Başlangıç dahil, bitiş hariçtir. Seçimler sayfa adresinde saklanır. Arama metnindeki özel bilgileri bağlantı paylaşmadan önce temizleyin. Satıra dokunarak tam mesajı açın. |
| Saklama ve maskeleme | **Log arşivi → Veri koruma** ekranından temizliği önizleyin ve yeni loglarda hangi değerlerin gizleneceğini seçin. |
| Canlı izleme | **Canlı loglar** ekranını açın veya takip edilen servis ya da konteynerin satırından **Canlı izle** simgesini seçin. |
| Kural ekleme | Kaynağın **Alarm kuralı** simgesinden **Genel** bölümünü açın. Örneğin `connection refused` yazın. Birden fazla koşul ve istisna için **Koşullar** bölümünü kullanın. |
| Log alarmını kapatma | **Alarmlar → alarm → İlgili loglar** ile son olayın önceki ve sonraki beş dakikasını inceleyin. Sorun giderildiğinde **Çözüldü olarak işaretle** seçin. |
| Kesintileri izleme | **Alarmlar → Alarm türü → Sistem sağlığı** ile kesintileri listeleyin. Ayrıntıda başlangıç, süre ve kapanış görünür. |
| Güncellemeyi duraklatma | Üst çubuktaki duraklatma düğmesi ekranı dondurur. Sunucu ve ajan veri toplamaya devam eder. |

İlk takip anından sonraki **tüm seviyeler** merkezi arşive kaydedilir. Önceden birikmiş günlükler taranmaz. İzlemeyi durdurup yeniden başlatınca yeni bir başlangıç zamanı kaydedilir. Envanter ve genel bakış beş saniyede bir yenilenir. Panel kapalıyken de loglar işlenir.

Ajan, [journalctl](https://www.freedesktop.org/software/systemd/man/latest/journalctl.html) ile birime ait kayıtları ve [docker logs](https://docs.docker.com/reference/cli/docker/container/logs/) ile konteynerin standart çıktı ve hata akışını okur. Önce journald önceliklerini, ardından JSON `level` veya `severity` bilgisini ve düz metin eşleşmelerini kullanır. Örnek tetikleyiciler `ERROR`, `FATAL`, `panic` ve `OutOfMemory`. Aynı kaynak, önem derecesi ve mesaj için tekrarlar tek açık alarmda sayılır. Çözülen hata yinelenirse yeni alarm açılır. Yeni sürümde aşağıdaki ayarlarla bu davranışı kaynak başına değiştirebilirsiniz.

### Sistem ölçümleri

Yeni Linux ajanı, log seçiminden bağımsız olarak yaklaşık 10 saniyede bir makine ölçümlerini merkeze yollar. **Ajanlar → Sistem ölçümleri** görünümünde birden fazla disk veya GPU varsa en yüksek kullanım gösterilir. Bir makineyi seçerek disk bölümünü veya GPU’yu değiştirebilirsiniz.

![Örnek ajanların kaynak kullanımını karşılaştırma](docs/metrics-list.png)

| Ölçüm | Nasıl okunur? |
|---|---|
| CPU | Tüm mantıksal işlemcilerin iki örnek arasındaki kullanım yüzdesi. Boşta geçen süre ve G/Ç beklemesi kullanım dışında kalır. |
| RAM | [Linux çekirdeğinin](https://docs.kernel.org/filesystems/proc.html) bildirdiği toplam bellekten `MemAvailable` çıkarılır. Kullanım ve toplam kapasite birlikte görünür. |
| Disk | Kök dizin ve desteklenen yerel bölümler. Kullanılan alanın kullanılan ve kullanıcıya açık boş alan toplamına oranı, `df` gibi yukarı yuvarlanır. Ayrılmış bloklar nedeniyle kullanılan ve boş alanın toplamı kapasiteden küçük olabilir. %90 ve üzeri panelde vurgulanır. Bu uyarı bildirim göndermez. |
| NVIDIA GPU | [NVML](https://docs.nvidia.com/deploy/nvml-api/latest/api/group__nvmlDeviceQueries.html) ile GPU kullanım yüzdesi, sıcaklık ve kullanılan/toplam GPU belleği ayrı ayrı okunur. Kullanımın sıfır olduğu bir anda bellekte hâlâ model bulunabilir. Desteklenmeyen ölçümler boş gösterilir. |

**Geçmiş** görünümünde son 1, 6 veya 24 saati seçin. Merkez her UTC dakikasındaki son örneği saklar. Grafikte sırasıyla 1, 5 ve 15 dakikalık aralıkların son değerleri gösterilir. Anlık zirveler örnekler arasında kalabilir. Grafikte bir noktayı seçerek, klavyede yön tuşlarını kullanarak veya **Ölçüm tablosu** bölümünü açarak zamanı ve değeri okuyabilirsiniz.

**Disk alarmı** için ajan ayrıntısında **Sistem ölçümleri → Disk → Disk doluluğu alarmı** bölümünü açın. Yönetici açılış ve kapanış yüzdelerini, bekleme süresini ayarlayabilir. Başlangıçta kapalıdır. Önerilen ayarlarda bir bölüm 10 dakika boyunca en az %90 doluysa tek bir ajan alarmı açılır. Etkilenen bütün bölümler %85’in altına düştüğünde kapanır. Eksik ölçüm iyileşme sayılmaz. Merkezde **Veri koruma** ekranında SQLite ile WAL boyutunun toplamını ve diskteki boş alanı görebilirsiniz.

![Makinedeki ölçümler ve işlemci kullanım geçmişi](docs/metrics.png)

Ajan çevrimdışıysa veya 35 saniyedir ölçüm gelmediyse panel son veriyi **Güncel değil** olarak işaretler. Eksik aralıklar grafikte boş kalır. GPU okunamadığında diğer ölçümler ve log takibi sürer. Eski ajanlar log toplamaya devam eder. Sistem ölçümleri için önce merkezi, sonra ilgili makinedeki [ajan ikili dosyasını](#kalıcı-docker-takibi) güncelleyin.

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

### Canlı loglar

**Canlı loglar** ekranı filtrelere uyan son 100 kaydı gösterir. Merkez yeni logları veritabanına yazınca ekrana gönderir. Ajanın kaynağı okuma ve merkeze aktarma süresi bu gecikmeye dahildir. En son eklenen satır alttadır. Gecikmeli gelen bir kaydın olay saati önceki satırdan daha eski olabilir.

![Canlı log ekranında sistem servisleri ve Docker kayıtları](docs/live.png)

- Ajanı seçtikten sonra kaynağı, log seviyesini veya mesajı süzün. **Arşivde aç** ve **Canlı izle** arasında geçerken bu dört filtre korunur. Tarih aralığı arşive özgüdür.
- **Duraklat** ile veya yukarı kaydırarak görüntüyü sabitleyin. Yeni eşleşmeler sayılır, arşiv ve alarmlar çalışmaya devam eder. **Devam et** sizi en sona götürür. Arada 100'den fazla kayıt geldiyse daha eskilerine arşivden ulaşabilirsiniz.
- **Satırları sar** uzun metinleri alt satıra geçirir. Bir kayda tıklayarak tam metni açabilir ve kopyalayabilirsiniz. Klavyede ok tuşları kayıtlar arasında, **Home** ve **End** listenin başı ve sonu arasında geçiş yapar. **Enter** ayrıntıyı açar, **Escape** kapatır.
- **Bağlı** ifadesi tarayıcının merkezle bağlantısını gösterir. Ajan çevrimdışıysa veya seçilen kaynak artık envanterde yoksa ekran ayrıca uyarır. Otomatik Docker geçişinde açık ekran aynı kaynağı izlemeyi sürdürür.
- Sekme arka plana geçtiğinde bağlantı kapanır. Tekrar görünür olduğunda veya ağ geri geldiğinde akış son alınan konumdan devam eder. Sunucu yeniden başlarsa tekrar oturum açın.

Canlı log akışı mevcut Linux ajanlarıyla çalışır. Ters vekil kullanıyorsanız `/api/v1/logs/stream` için yanıt tamponlamasını kapatın ve okuma zaman aşımını 10 saniyelik bağlantı kontrolünden uzun tutun.

### Kalıcı Docker takibi

**Ajanlar → makine → Docker** bölümünde konteyner adına tıklayın. **Konteyner yeniden oluşturulduğunda takibe devam et** seçeneği varsayılan olarak açıktır. İlk kez log toplamak için yine **Takip et** düğmesine basın. Takibi bıraktığınız kaynaklar kendiliğinden açılmaz.

![Docker takip ayarları ve aynı servisin kimlik değişikliği](docs/docker-tracking.png)

| Satırdaki takip biçimi | Eski kimlik envanterden kaybolduğunda |
|---|---|
| **Compose** | Aynı ajanda proje ve servis adı birlikte eşleşmelidir. Örneğin `corvo-identify` projesinin `face-engine` servisi yeni bir adla oluşturulsa da takip sürebilir. |
| **Ada göre** | Compose kimliği bilinmiyorsa merkez aynı ajanda konteyner adını tam olarak arar. Aynı adı farklı işler için kullanıyorsanız otomatik geçişi kapatın. |
| **Sabit ID** | Otomatik geçiş kapalıdır. Yeni konteyneri ayrıca seçin. Tek seferlik Compose görevleri de bu şekilde izlenir. |

Merkez, mevcut kimlik hâlâ envanterdeyse onu izler. Eksik envanterde, birden fazla eşleşmede veya yeni kaynağın kendi takibi, ayarları ya da geçmişi varsa geçişi bekletir. Bilinen Compose kimliği doğrulanamazsa yalnızca ada dayanarak geçiş yapmaz. Başka ajandaki aynı adlı konteynerler birbirinden bağımsızdır.

Başarılı geçişte kaynak numarası, son okuma konumu, arşiv, alarm kuralları ve bildirim tercihleri korunur. **Değişiklik geçmişi** eski ve yeni kimliği, varsa ad değişikliğini, zamanı ve eşleşme yöntemini gösterir. Yeni konteynerde son okuma konumundan itibaren erişilebilen loglar toplanır. Silinen konteynerden merkeze henüz aktarılmamış loglar geri getirilemez.

**Yükseltme sırası** — Önce merkezi güncelleyin. Mevcut takipler de otomatik geçişten yararlanır. Eski ajanlar Compose etiketi göndermez. Compose ile izlemek için ilgili Linux makinesinde mimariye uygun yeni paketin dizininden aşağıdaki adımları uygulayın. Bu işlem mevcut ajan kaydını, anahtarı ve systemd ayarlarını korur.

```bash
sudo install -m 0755 logscope-agent /usr/local/bin/logscope-agent.new
sudo mv /usr/local/bin/logscope-agent.new /usr/local/bin/logscope-agent
sudo systemctl restart logscope-agent
sudo systemctl is-active logscope-agent
```

Sonraki eşitlemede panelde **Compose** yazısını, proje ve servis adlarını doğrulayın. Ajan kurulumu için tekrar SSH parolası girmeniz gerekmez.

### Kubernetes takibi

**Yönetici olarak bağlamak için** HTTPS panelinde **Ajanlar → makine → Ajanı yönet → Kubernetes → Aç** seçin. Eski sürümde önce **Ajanı güncelle** işlemini tamamlayın. Mevcut namespace adını ve SSH bilgilerini girin, parmak izini doğrulayın ve onay için ajan adını yazın. Hedefin yerel kubeadm kontrol düzlemi olması gerekir. [Panelden erişim ve elle kurulum](docs/KUBERNETES.md#panelden-erişim) bölümünde gereksinimler ve kapatma adımları yer alır.

**Kubernetes** sayısı iş yüklerini, Pod’ları ve konteynerleri birlikte sayar. Yeni izin verilmesiyle yalnızca envanter gelir. Loglar için **Takip et** seçin.

**Ajanlar → makine → Kubernetes** ekranı Pod’ları namespace başlıkları altında toplar. Başlığa dokunarak grubu daraltın. Pod’un solundaki ok konteynerleri, adı ise ölçümleri ve Kubernetes olaylarını açar. **Son log** sütunundaki zamana tıklayarak arşive gidin. Yeni bir takipte ilk satır gelene kadar **Log bekleniyor** görünür.

![Bir namespace içindeki örnek Pod listesi](docs/kubernetes.png)

- Tüm replikaları izlemek için **İş yükleri** sekmesinden **Deployment** seçin ve örneğin `face-engine` satırında **Takip et** düğmesine basın. Pod yenileme ve ölçeklemede aynı kural korunur.
- Tek bir Pod veya konteyner seçimi Pod UID’sine bağlıdır. Yeni bir Pod aynı adı kullansa bile eski takibin kayıtlarına eklenmez.
- Arşiv ve canlı akışta **Kayıt türü → Kubernetes olayları** seçeneğini kullanabilirsiniz. Ayrıntı ekranında Pod ve konteyner bilgisi korunur.
- **Alarm kuralı → Genel** üzerinden bekleme süresini ve beş dakikadaki yeniden başlatma eşiğini ayarlayın. Eksik ölçümler nedenleriyle gösterilir.

Kubernetes erişimi isteğe bağlıdır. [Salt okunur hesap, ajan ayarları ve ölçümler](docs/KUBERNETES.md) kılavuzunu izleyin. Her kümeyi veya müşteri erişim sınırını ayrı bir ajan kimliği ile bağlayın. `Kubernetes 0` görülmesi ajanın henüz envanter bildirmediği veya izin verilen alanda kaynak bulunmadığı anlamına gelebilir.

### Akıllı alarm kuralı

**Ajanlar → makine → kaynak satırındaki alarm kuralı** yolunu izleyin. Takipten önce de kural hazırlayabilirsiniz. Kurallar yalnızca seçilen kaynaktan takip sırasında gelen yeni kayıtlara uygulanır.

| Ayar | Örnek değer | Etki |
|---|---|---|
| Hata eşiği | 10 | Aynı kaynaktaki farklı hata mesajları birlikte sayılır. 1 seçilirse her farklı hata hemen alarm açar. |
| Süre | 5 dk | Son beş dakikadaki onuncu benzersiz hata tek alarm açar. Sonraki hatalar açık alarmın sayısını artırır. |
| Mesajda geçen ifade | `connection refused` | Bilgi ve uyarı kayıtlarında da bu metin varsa anında ek alarm açar. Boş bırakılabilir. |
| Hatırlatma | 30 dk | Süre geçtikten sonraki ilk tekrar için bildirim gönderilir. Her açık alarm ve kanal ayrı izlenir. 0 hatırlatmayı kapatır. |
| Otomatik kapanma | 15 dk | Ajan bu süreyi yeni eşleşme olmadan başarıyla okuduğunda alarm kapanır. 0 ile yalnızca elle kapatılır. |
| Sessize al | Kapalı | Açıldığında kaynağın harici gönderimleri durur. Panel alarmı ve log kaydı sürer. |

Kritik kayıtlar eşiği beklemez. Hata eşiğinin varsayılanı 1, süre 5 dakika, hatırlatma ve otomatik kapanma 0 dakikadır. Eşik sayımında olay zamanı kullanılır. Tekrar gönderilen bir kayıt ikinci kez sayılmaz. Açık eşik alarmı kapandıktan sonra sayım yeniden başlar. Otomatik kapanma için ajanın güncel veriye yetişmiş olması gerekir. Ajanın bağlantısının kesilmesi bir iyileşme sayılmaz. Otomatik kapanma yalnızca hatanın tekrar görülmediğini bildirir.

**Benzer hataları grupla** seçeneği sayı, UUID, uzun onaltılık kimlik ve zaman farklarını alarm anahtarında yok sayar. `HTTP 404` ve `HTTP 500` ile `status=` biçimindeki kodlar ayrı tutulur. Arşiv her kaydı saklar. Alarm son örneği gösterir. Ayar değişince açık alarmlar korunur, ilk yeni kayıt ayrı bir grup açabilir. Sayı farkının anlamlı olduğu kaynaklarda kapalı bırakın.

**Devam satırlarını birleştir** seçeneği yeni ajanda, aynı okuma aralığında en fazla iki saniye arayla gelen girintili satırları ve hata izlerini birleştirir. Bir grup en fazla 128 satır ve 512 KiB olur. Kubernetes olayları, farklı konteynerler ve yeniden başlayan konteynerin önceki akışı ayrı kalır. İki seçenek de başlangıçta kapalıdır.

Kaynağın bildirdiği seviye önceliklidir. Merkez JSON (`levelname`, `log.level` ve sayısal Pino seviyeleri dahil), logfmt, klog ve satır başındaki seviye etiketlerini tanır. Açık seviye yoksa HTTP erişim kayıtları ve Türkçe dahil hata ifadeleri değerlendirilir. Arama, metin kuralları ve yerel analiz `I İ ı i` harflerini eşdeğer kabul eder.

### Alarmları inceleme ve çözme

Liste en son tekrarlanan alarmı üstte gösterir. Seviye, durum, tür, ajan, kaynak ve metinle süzebilirsiniz. **Alarm seç** ile birden fazla açık log alarmını işaretleyip **Seçilenleri çöz** düğmesine basın. Onaydan önce sayıyı kontrol edin. Kullanıcı yetkisi veya seçimdeki bir alarmın durumu değişirse hiçbir alarm çözülmez. Her çözüm ayrı denetim kaydı oluşturur. Sağlık alarmları iyileşme ölçümünü bekler.

### Koşul grupları ve istisnalar

Ödeme isteği 5xx yanıtı aldığında, uygulama mesajı bilgi seviyesinde yazsa bile alarm açmak için **Alarm kuralı → Koşullar** bölümüne gidin.

1. **Grup ekle** ile bir grup açın. **Tümü (VE)** seçiliyken ilk koşulu **Metin içerir** yapın ve `checkout` yazın.
2. **Koşul ekle** ile **Regex** seçin ve `status=5[0-9]{2}\b` girin. İki koşulun da aynı mesajda gerçekleşmesi gerekir.
3. **Hariç tut → İstisna ekle** ile `healthcheck` metnini ekleyin.
4. **Kuralı dene** bölümünde `INFO checkout status=503` ve `ERROR checkout status=503 healthcheck` satırlarını tek tek deneyin. İlk satır özel alarm açar, ikincisi yalnızca arşive girer. Deneme sırasında örnek saklanmaz, alarm açılmaz ve bildirim gönderilmez.
5. **Kaydet** ile kuralı uygulayın. **Log arşivi** içinde bir kaydı açarak alarm dışında kalma nedenini görebilirsiniz.

![Checkout isteklerindeki 5xx yanıtlarını izleyen ve healthcheck kayıtlarını hariç tutan kural](docs/rules.png)

| Kural modu | Yeni kayıtlara etkisi |
|---|---|
| **Ek eşleşme** (varsayılan) | Hatalar mevcut eşiğe tabidir. Basit metin veya koşul gruplarıyla eşleşen bilgi ve uyarı kayıtları da alarm açar. |
| **Yalnızca eşleşenler** | Sadece gruplardan geçen hatalar eşiğe sayılır. Eşleşen bilgi ve uyarı kayıtları hemen alarm açar. **Genel** bölümündeki basit metin saklanır ve bu modda kullanılmaz. |

**Seviyesi açıkça kritik olan kayıtlar her iki modda da hemen alarm açar.** Koşullar bölümünde kritik seviyesi yalnızca mesajdan çıkarılmış kayıtlar için istisnaları ayrıca etkinleştirebilirsiniz. Diğer seviyelerde tek bir istisna eşleşmesi alarmı ve eşik sayımını engeller. Kuralı sonradan değiştirmek arşivi, geçmiş alarm kararlarını veya sağlık takibini değiştirmez.

**Tümü (VE)** ve **En az biri (VEYA)** seçeneklerini hem grup içinde hem gruplar arasında kullanabilirsiniz. Aynı kayıt birden çok koşulu sağlasa da bir kez sayılır. Bir kaynakta en fazla 6 grup, grup başına 6 koşul ve ayrıca 8 istisna tanımlanabilir. **Metin içerir** büyük ve küçük harf ayrımı yapmaz. Regex bu ayrımı yapar. Örneğin `(?i)timeout` hem `timeout` hem de `TIMEOUT` ile eşleşir.

### Sistem sağlığı

![Örnek servis ve konteyner kesintileri](docs/health.png)

**Alarmlar** ekranında **Sistem sağlığı** filtresini seçin. **Ajan bağlantısı**, **GPU sürücüsü**, **Servis durumu**, **Docker durumu** ve **Kubernetes sağlığı** filtreleriyle listeyi daraltabilirsiniz. **Kapananlar** önceki kesintileri gösterir. Ajan ayrıntısındaki açık sağlık alarmı bağlantısı listeyi o makineye göre süzer.

| Denetim | Alarm açılır | Alarm kapanır |
|---|---|---|
| Ajan bağlantısı | Daha önce bağlanan ajandan 60 saniye boyunca geçerli envanter veya log paketi alınmazsa | İlk geçerli envanter ya da log paketi geldiğinde |
| GPU sürücüsü | NVML sürüm uyuşmazlığı bildirirse veya çalışan sürüm diskteki modül ya da sistem NVML sürümünden farklıysa | Sürüm farkı görülmeden geçerli GPU ölçümü geldiğinde |
| systemd servisi | İzlenen servis iki ardışık kontrolde durmuş, başarısız veya envanterden kaybolmuşsa | Aynı birim yeniden etkin olduğunda |
| Docker konteyneri | İzlenen konteyner iki ardışık kontrolde çalışmıyorsa veya envanterde yoksa | Mevcut veya otomatik eşleşen yeni konteyner çalıştığında |
| Kubernetes sağlığı | İzlenen kaynakta hata nedeni, süre veya yeniden başlatma eşiği saptandığında | Aynı koşulun düzeldiği doğrulandığında |

Merkez ilk açılışta ajanlara 60 saniye tanır ve ardından bağlantıları beş saniyede bir denetler. İlk bağlantıyı bekleyen ajanlar için alarm açılmaz. Ajan çevrimdışı kaldığında altındaki kaynakların son durumu korunur. Erişilemeyen envanter tek başına kaynak kesintisi sayılmaz. Aralarında en az bir dakika olan iki ölçüm birleştirilmez. systemd'nin etkin kabul ettiği `exited` durumundaki tek seferlik servisler çalışmasını tamamlamış sayılır.

Kaynak sağlığı takiple birlikte varsayılan olarak açılır. Zamanlanmış işler gibi sürekli çalışması gerekmeyen kaynaklar için **Alarm kuralı** içindeki **Servis durduğunda alarm aç** veya **Konteyner durduğunda alarm aç** seçeneğini kapatın. Bu ayar log aktarımını etkilemez. Takibi veya sağlık denetimini kapatmak mevcut kesintiyi **İzleme durduruldu** olarak arşivler ve bekleyen kesinti bildirimlerini iptal eder.

Her kesinti tek alarm açar. Sağlık alarmlarını merkez otomatik kapatır. Log eşiği, hatırlatma veya sessizlik süresi bu alarmlara uygulanmaz. Eşleşen etkin kanallar açılışı ve ardından doğrulanmış iyileşmeyi alır. Kaynağı sessize almak o kaynağın dış bildirimlerini de durdurur. Ajan bağlantısı ve GPU sürücüsü alarmları makineye aittir ve birbirinden bağımsız kapanır. NVIDIA erişimi kapatılırsa açık GPU alarmı **İzleme durduruldu** olarak arşivlenir ve bekleyen bildirimleri iptal edilir.

**Sürüm yükseltme** öncesinde [veritabanını ve bildirim anahtarını yedekleyin](#yedek-ve-anahtar-yenileme). Merkez ilk açılışta alarm tablosunu tek işlemde günceller. Eski ajanlar aynı protokolle devam eder.

### Hata analizi

**Alarmlar**, **Log arşivi** veya **Canlı loglar** ekranında bir satırı açın. **Hata analizi → Analiz et** seçin. Sonuçta olası neden ve önerilen adımlar görünür. Bağlam varsa **İncelenen diğer kayıtlar** bölümünden hangi satırların kullanıldığını kontrol edebilirsiniz. **İptal et** isteği durdurur. **Yeniden analiz et** o sırada arşivde bulunan kayıtlarla yeni bir değerlendirme yapar.

![Örnek veritabanı alarmı, yerel model açıklaması ve maskelenmiş iki kayıt](docs/analysis.png)

- **Yerel yapay zekâ** olası nedeni açıklar. Belirgin bir hata kalıbı veya sağlık alarmı varsa ona ait kontrol listesi kullanılır. Diğer hatalarda model, yakın uyarı ve hataların desteklediği listeler arasından seçim yapabilir. Önce günlükleri ve ölçümleri karşılaştırın. Model yanılabilir.
- **Kural tabanlı** sonuç model gerektirmez. Demo, olağan bilgi kayıtları, modelin kapalı veya meşgul olması, 35 saniyede yanıt vermemesi ya da yanıtın doğrulanamaması halinde panel sebebini belirtir.
- Analiz komut çalıştırmaz, alarm durumunu değiştirmez ve bildirim göndermez. Adımlar uygulamadaki sabit kontrol listelerinden gelir. Sonuçlar veritabanına kaydedilmez.

Merkez, seçili mesajdan en çok 640 karakter ve aynı kaynaktan önceki iki dakika ile sonraki bir dakika içinde en çok dört farklı satır kullanır. Her ek satır 180 karakterle sınırlıdır. Ajan bağlantısı ve GPU sürücüsü alarmlarında ek satır kullanılmaz. Analiz için parola, erişim anahtarı, e-posta, çerez ve özel alanlar yeniden maskelenir. Arşiv ayarları kapalıyken de bu kontrol uygulanır. Maskeleme her serbest metni tanıyamaz. Uygulamalarınızın loglara sır yazmasını önleyin.

#### GPU ve model seçimi

**Alarmlar → Analiz ayarları** ekranında çalışma modunu ve modeli seçip **Kaydet** düğmesine basın. Seçim tüm merkez için geçerlidir. **Denemeyi başlat** kayıtlı ayarla örnek bir veritabanı bağlantı hatasını inceler. Gerçek logları okumaz ve alarm açmaz. Model ilk istekte yüklenir. Yanıtta kullanılan işlemci, model ve geçen süre görünür.

![Analiz ayarları ve merkezdeki modelin GPU belleği](docs/analysis-settings.png)

| Mod | Çalışma biçimi |
|---|---|
| Otomatik | Varsayılan seçimdir. Model dosyasının boyutuna ek olarak en az 1,5 GiB boş GPU belleği varsa CUDA kullanır. |
| GPU | CUDA'ya öncelik verir. Ek boş bellek eşiği 1 GiB olur. Paylaşılan kartlarda diğer işlere daha az alan kalabilir. |
| CPU | Yalnızca işlemciyi ve sistem belleğini kullanır. |

Eşikler yükleme öncesi tahmindir. Merkez görünür NVIDIA kartları arasından en fazla boş alanı olanı seçer. Kart yoksa veya alan yetersizse analizi CPU ile yapar. CUDA yüklenemezse ya da analiz başarısız olursa aynı istek kalan süre içinde bir kez CPU ile denenir. Yeni isteklerde bir dakika sonra CUDA tekrar denenebilir. CPU da çalışamazsa kurallara dönülür. Bu işlem hiçbir ajanı veya izlenen servisi yeniden başlatmaz.

Bellek ekranında modelin RAM kullanımı süreçteki yerleşik bellektir (RSS). GPU değeri yalnızca model sürecine aittir. Kartın diğer kullanımı ve boş alanı ayrı gösterilir. Yüklü GPU modelinde boş alan 512 MiB altına düşerse sonraki istekte CPU'ya geçilir. Aynı anda tek model çalışır. Seçimi değiştirmek veya 90 saniye analiz yapmamak modeli bellekten çıkarır. İlk analiz yükleme nedeniyle daha uzun sürebilir.

#### Yerel modeli etkinleştirme

Yalnızca merkezde gereklidir. Ajanları güncellemeniz gerekmez. Pakette `logscope-ai` yöneticisi bulunur. Model ve [llama.cpp sunucusu](https://github.com/ggml-org/llama.cpp/blob/master/tools/server/README.md) ayrıca sağlanır. CUDA için uygun NVIDIA sürücüsü, `nvidia-smi`, CUDA destekli `llama-server` ve eşleşen kütüphaneler gerekir. Linux amd64 üzerinde b11684 ile Qwen3.5 2B Q4_K_M ve Gemma 4 E4B Q4_0 denendi. Her yeni modelin Türkçe yanıtlarını, JSON şeması desteğini, süre ve bellek ihtiyacını doğrulayın.

Başka bir model eklemek için güvenilir GGUF dosyasını başlangıç modeliyle aynı dizine kopyalayın. Harf veya rakamla başlayan, ASCII harf, rakam, nokta, kısa çizgi veya alt çizgi içeren `.gguf` adları kullanın. Sembolik bağlantılar listelenmez. Varsayılan dosyayı koruyun. Dosya tamamen kopyalanınca paneli yenileyin. Listelenmesi modelin başarıyla yüklenebileceğini garanti etmez. Başka bir adla ekleyip **Denemeyi başlat** ile doğrulayın.

Başlatma betiği `flock` ve eski bir soketi kontrol etmek için Python 3 kullanır. Model ile merkez aynı Linux kullanıcı hesabıyla çalışmalıdır. Merkez bağlantının karşı ucundaki kullanıcıyı veri göndermeden önce doğrular. Soket yolu mutlak, en fazla 107 bayt uzunluğunda ve `.sock` uzantılı olmalıdır.

Kaynak dizininde, sunucu ve model dosyalarının yollarını kendi makinenize göre değiştirin. Açılmış Linux paketinde betiğin yolu `./run-ai.sh` olur.

```bash
install -d -m 0700 "$PWD/.runtime/analysis"
LD_LIBRARY_PATH=/opt/logscope-ai LLAMA_SERVER=/opt/logscope-ai/llama-server \
  ./deploy/run-ai.sh /opt/logscope-ai/model.gguf "$PWD/.runtime/analysis/logscope.sock"
```

Betik `logscope-ai` yöneticisini başlatır. Model sunucusu TCP portu açmaz. Ayar dosyası varsayılan olarak soketin yanındaki `selection.json` dosyasıdır. Ayrı bir konum için `LOGSCOPE_AI_STATE` ile kullanıcıya ait 0700 izinli dizin verin. İkinci terminalde aynı kullanıcıyla merkezi başlatmadan önce `export LOGSCOPE_AI_SOCKET="$PWD/.runtime/analysis/logscope.sock"` çalıştırın. Kaynak dizinindeki `scripts/start-lan.sh` bu soket önceden açılmışsa onu otomatik bulur. `LOGSCOPE_AI_SOCKET=` ile başlatmak modeli devre dışı bırakır. Aynı sokette yönetici tekrar erişilebilir olduğunda merkezi yeniden başlatmak gerekmez.

**Kalıcı systemd kurulumu** için önce normal merkez kurulumunu tamamlayın. Güvendiğiniz derlemeyi, ortak kütüphaneleri ve modeli yöneticiye ait `/opt/logscope-ai/` dizinine yerleştirin. Birim `llama-server` çalıştırılabilir dosyasını ve `model.gguf` dosyasını bu dizinde bekler. Servis hesabı bunları okuyabilmelidir. Açılmış paketten isteğe bağlı birimi kurun.

```bash
sudo install -m 0755 logscope-ai /usr/local/bin/logscope-ai
sudo install -m 0755 run-ai.sh /usr/local/bin/logscope-run-ai
sudo install -m 0644 logscope-ai.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable logscope-ai.service
sudo systemctl restart logscope-ai.service
sudo systemctl is-active logscope-ai.service
sudoedit /etc/logscope/server.env
```

Mevcut ayarları koruyup ayrı satıra `LOGSCOPE_AI_SOCKET=/run/logscope-ai/logscope.sock` ekleyin. Bakım zamanında `sudo systemctl restart logscope-server` çalıştırın ve panele yeniden giriş yapın. **Analiz ayarları** ekranında modeli deneyin. Tercihler `/var/lib/logscope-ai/selection.json` konumunda saklanır. Sorun halinde `sudo journalctl -u logscope-ai -n 30` ile yöneticinin açılışını kontrol edin.

**Faz 14'ten yükseltme** sırasında yeni merkez ikilisiyle birlikte model yöneticisini, betiği ve systemd birimini de güncelleyin. Önceki doğrudan soket bağlantısı analiz yapmaya devam eder. Panelden model ve aygıt seçmek için yeni yönetici gerekir.

### Bildirim kanalları

![Bildirim kanalları ve gönderim geçmişi](docs/notifications.png)

HTTPS yönetici panelinde **Bildirimler** bölümünü açın. İlk kurulumda tüm kanallar kapalıdır. Bağlantı bilgilerini girip **Kaydet** seçin. **Test gönder** kayıtlı hedefe tek bir deneme gönderir. Durumu gönderim geçmişinde kontrol edin. Kanal kapsamını **Yönlendirme** ile belirleyin. Ardından **Düzenle → Otomatik bildirimleri aç → Kaydet** ile yeni alarmları etkinleştirin. Demo üzerinden dışarıya mesaj gönderilemez.

- **Telegram** için bot anahtarını ve sohbet kimliğini girin. Gruba botu ekleyin ya da birebir sohbeti başlatın. Gönderim [Telegram Bot API](https://core.telegram.org/bots/api#sendmessage) üzerinden yapılır.
- **E-posta** için SMTP adresini, portu, tek gönderen ve tek alıcı adresini girin. [STARTTLS](https://pkg.go.dev/net/smtp#Client.StartTLS) veya doğrudan TLS gerekir. Kimlik doğrulamalı sunucularda kullanıcı adı ve PLAIN uyumlu parola veya uygulama parolası kullanın.
- **Webhook** bir HTTPS adresine JSON gönderir. Yönlendirme takip edilmez. Alıcının 2xx yanıtı başarılı sayılır. Yeniden denemelerde aynı `Idempotency-Key` değeri kullanılır. [Örnek istek](docs/API.md#bildirimler) API belgesindedir.

Açılış, hatırlatma, elle kapanış ve otomatik kapanış olayları gönderilir. Mesajda ajan ve kaynak adı, seviye, tekrar sayısı ve tanımlıysa merkez bağlantısı yer alır. Ham log metni gönderilmez. Son 50 gönderim panelde görünür. Hatalı alarm gönderimleri 15 saniye, 1 dakika ve 5 dakika sonra yeniden denenir. Telegram hız sınırı dışında test gönderimleri tekrarlanmaz. Merkez yeniden başlarsa sıradaki işler devam eder. Alıcı yanıt vermeden bağlantı koparsa tekrar teslim mümkündür. Kanal değişikliği veya kaldırma, eski hedef için sırada bekleyen gönderimleri iptal eder.

Özel ağdaki SMTP veya webhook sunucusu için merkezde `LOGSCOPE_NOTIFY_PRIVATE_HOSTS` değişkenine izin verdiğiniz tam hedef adlarını veya özel IP adreslerini virgülle ayırarak yazın. Örneğin `LOGSCOPE_NOTIFY_PRIVATE_HOSTS=posta.example.internal,hooks.example.internal`. Servis kurulumunda `/etc/logscope/server.env` dosyasını kullanıp merkezi yeniden başlatın. Özel hedefler için de geçerli TLS sertifikası gerekir. Loopback ve bağlantı yereli adresleri kabul edilmez.

### Müşteri başına bildirim hedefi

**Yeni hedef türü → Hedef ekle** bölümünden örneğin **Ankara** ve **İzmir** için iki ayrı Telegram hedefi tanımlayın. Her hedefte **0 kural → Müşteri grubu** ile ilgili grubu ve alarm türlerini seçin. Önizleme ile kapsamı doğrulayın. **Düzenle** bölümünden otomatik gönderimi açın. Yeni hedef başlangıçta hiçbir gruba gönderim yapmaz. Önceden tanımlı üç kanalın bağlantıları ve kuralları korunur. Aynı müşteriye iki hedef eşleşirse ikisine de gönderilir.

- Telegram’da aynı hedef için 30 saniye içinde sırada biriken en az üç açılış, en çok 20 alarm içeren bir özete dönüşür. Kapanışlar, testler ve hatırlatmalar ayrı gönderilir. HTTP 429 alındığında `retry_after` kadar beklenir. Belirtilmemişse 30 saniye, en çok bir gün beklenir. Bu bekleme hata denemesi sayılmaz.
- Webhook ayarında en az 32 baytlık rastgele bir **İmza anahtarı** tanımlayabilirsiniz. Aynı anahtarı alıcıya güvenli şekilde aktarın. Panel anahtarı tekrar göstermez. [İmza doğrulama sözleşmesi](docs/API.md#webhook-imzası).

### Merkezi başka makineden izleme

Merkezden bağımsız bir Linux makinesinde Python 3 ve systemd ile çalışır. Aşağıdaki komutlar paket dizininden uygulanır. Kaynak depoda dosyalar `deploy/` altındadır.

```bash
sudo install -D -m 0755 logscope_watch.py /usr/local/lib/logscope/logscope_watch.py
sudo install -m 0644 logscope-watch.service logscope-watch.timer /etc/systemd/system/
sudo touch /etc/logscope-watch.env
sudo chmod 600 /etc/logscope-watch.env
sudoedit /etc/logscope-watch.env
```

`/etc/logscope-watch.env` içinde merkezin HTTPS adresini ve bağımsız bir HTTPS bildirim alıcısını belirtin. Özel CA kullanıyorsanız yalnızca herkese açık CA sertifikasını izleyicinin okuyabileceği yere kurun.

```ini
LOGSCOPE_WATCH_URL=https://logs.example.org:18443
LOGSCOPE_WATCH_WEBHOOK=https://alerts.example.org/incoming
# LOGSCOPE_WATCH_CA=/etc/logscope-watch-ca.pem
```

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now logscope-watch.timer
sudo systemctl list-timers logscope-watch.timer
```

İzleyici dakikada bir `/healthz` yanıtını denetler. Üç ardışık başarısızlıkta `{"service":"logscope","event":"down"}` ve düzelince `recovered` olayını gönderir. Gönderim başarısız olursa bir sonraki kontrolde güncel durumu yeniden değerlendirir. Merkezdeki Telegram ayarlarını ve anahtarları kullanmaz.

### Bildirim yönlendirme

Yönetici olarak **Bildirimler** ekranında ilgili kanalın **Yönlendirme** düğmesini açın. Filtre varsa aynı düğme kural sayısını gösterir. Varsayılan **Tüm alarmlar** seçeneği, gruba atanmamış ajanlar dahil her makineyi kapsar. Merkez güncellendiğinde mevcut kanallar bu davranışı korur. Ajan güncellemesi gerekmez.

Örneğin `face-engine` hatalarını webhook üzerinden, GPU sorunlarını e-posta ile almak için şu adımları izleyin.

1. Webhook için **Yalnızca kurala uyanlar → Tek kaynak** seçin. Ajanı ve takip ettiğiniz `face-engine` konteynerini seçin. **Log hatası**, **Kritik log** ve **Docker durumu** kutularını işaretleyip kaydedin.
2. E-posta için **Yalnızca kurala uyanlar → Müşteri grubu** seçin. Grubu seçip **GPU sürücüsü** kutusunu işaretleyin. Diğer makineleri de kapsamak için **Tüm ajanlar** seçeneğini kullanabilirsiniz.
3. **Yönlendirmeyi dene** üzerinden bir ajan, kaynak ve alarm türü seçip **Sonucu göster** düğmesine basın. Panel her kanalın eşleşmesini, kanalın açık olup olmadığını ve varsa sessize alma veya bakım durumunu gösterir. Bu işlem alıcıya mesaj göndermez. Gerçek bağlantı denemesi için **Test gönder** kullanılır.

![Bir Docker kaynağı için bildirim yönlendirme kuralları](docs/notification-routing.png)

**Her kanal bağımsızdır.** Webhook için kural tanımlamak Telegram veya e-posta kapsamını değiştirmez. Bir kanala 32 kurala kadar ekleyebilirsiniz. Herhangi bir kural eşleşirse o kanala tek bildirim hazırlanır. Bir kaynağa ait kural ajanın bağlantı veya GPU alarmlarını kapsamaz. Filtreleri kaldırmak için **Tüm alarmlar** seçeneğine dönün ve kapsam genişlemesini onaylayın.

- Filtreleri kanal bağlantısını kurmadan önce kaydedebilirsiniz. Kanalı silip tekrar bağladığınızda filtreler korunur. Her kanal türü tek hedefe gider.
- Müşteriye özel bir alıcı için **Müşteri grubu** seçin. Aynı kanaldaki diğer kurallar da bağımsız olarak gönderime izin verir. Gruptan ajan çıkarıldığında veya filtre değiştiğinde kapsam dışı kalan bekleyen gönderimler iptal edilir. Gönderimine başlanmış bir mesaj alıcıya ulaşabilir.
- Yeni bir kural geçmiş alarmları yeniden göndermez. Kaynak sessize alma ve [planlı bakım](#planlı-bakım) geçerliliğini korur. Kurallar log toplamayı veya alarm oluşumunu değiştirmez.

### Planlı bakım

Yönetici olarak **Bildirimler → Planlı bakım → Bakım planla** yolunu izleyin. Bu işlem yalnızca merkezdeki bildirimleri etkiler. Ajanı güncellemeniz gerekmez. Loglar, ölçümler ve alarmlar kaydedilmeye devam eder.

1. Ajanı ve kapsamı seçin. Örneğin `face-engine` konteynerini yenileyecekseniz yalnızca onu seçin. Aynı makinedeki diğer servislerin, GPU’nun ve ajan bağlantısının bildirimleri devam eder. Makineyi yeniden başlatacaksanız **Tüm ajan ve kaynakları** seçeneğini kullanın.
2. **Hemen** veya **İleri tarih** seçin. Başlangıcı önümüzdeki 365 gün içinde tarayıcınızın yerel saatiyle belirleyebilirsiniz. Süre 1 dakika ile 7 gün arasındadır. İsterseniz yalnızca yöneticilerin görebileceği kısa bir not girin.
3. Bitiş saatini kontrol edip **Bakımı başlat** veya **Planı kaydet** seçin. Aynı hedefte çakışan planlara izin verilmez. Henüz başlamayan planı **İptal et**, süren bakımı **Bitir** ile sonlandırabilirsiniz. **Bakım geçmişi** son 20 işlemi gösterir.

![Örnek ajanlar için etkin ve ileri tarihli bakım planları](docs/maintenance-windows.png)

Bakım sırasında açılıp kapanan alarm için sonradan mesaj gönderilmez. Yeni alarm açık kalırsa bakım bitince eşleşen her etkin kanala güncel tekrar sayısıyla tek açılış bildirimi gönderilir. Önceden bildirilmiş bir alarmın kapanışı ve bekleyen yeniden denemeler bakım sonrasında devam eder. Bakım sırasında hatırlatmalar birikmez. Kaynağın kalıcı sessize alma ayarı korunur.

Planlar merkez yeniden başlasa da geçerlidir. **Test gönder** işlemi bakım sırasında da çalışır. Bakım başlamadan gönderimine başlanmış bir mesaj alıcıya ulaşabilir.

## 5. Verilerin saklanması ve sınırlar

**Log arşivi → Veri koruma** (`#protection`) ekranı tüm ajanların merkezi arşivini yönetir. Arşivdeki arama ve kaynak filtreleri bu işlemlere uygulanmaz. Değişiklik için yalnızca merkezi güncellemeniz yeterlidir. Demo modunda ayarları ve temizliği kaydetmeden deneyebilirsiniz.

![Geçici örnek arşivde temizleme ve maskeleme önizlemeleri](docs/protection.png)

### Saklama ve temizlik

**Otomatik temizlik başlangıçta kapalıdır.** Ekrandaki 30 gün ilk önizleme önerisidir. Kurumunuzun politikası belirlenene kadar loglar süresiz kalır.

1. **Saklama süresi** alanına 1–3650 arasında tam gün girip **Önizle** düğmesine basın. Merkez saatinden bu kadar 24 saatlik süre çıkarılır. Yalnızca bu sınırdan önce oluşan loglar kapsama girer. Gecikmeli gelen eski loglar da kapsama girebilir.
2. Silinebilir kayıt sayısını, geçici olarak korunanları ve ilk gruptaki mesaj boyutunu kontrol edin. Önizleme beş dakika geçerlidir. [Yedeğinizi](#yedek-ve-anahtar-yenileme) doğrulayın.
3. **Şimdi temizle** yalnızca önizlenen ilk grubu siler. Sonraki grup için yeniden önizleme ve onay gerekir. **Otomatik temizliği aç** ise sonraki kayıtları da kapsayan kalıcı bir karar verir. İki işlem de ayrıca onay ister.
4. Otomatik temizlik her dakika en eski kayıtlardan başlar. Üç saniyelik süre dolana veya uygun kayıt kalmayana kadar ayrı gruplar işler. Grup başına en fazla 2.000 log ve 16 MiB mesaj işlenir. Süreyi değiştirmek için yeni süreyle önizleyip **Süreyi güncelle** düğmesini kullanın. **Otomatik temizliği kapat** sonraki silmeleri durdurur. Paneli kapatmak veya ekran güncellemelerini duraklatmak temizliği durdurmaz.

Yarım kalan paketler ve kayan hata eşiği için gereken loglar, okuma konumu ilerleyene kadar korunur. Temizlik logları ve onlara bağlı istisna işaretlerini kaldırır. **Alarm metinleri ve geçmişi, bildirimler, ölçümler, kaynaklar, yerel günlükler ve yedekler korunur.** Bu nedenle eski bir alarmın ilgili logları artık arşivde bulunmayabilir.

**Geçmiş saklama süreleri** bölümünde çözülen alarmlar, biten teslimler ve denetim olayları için ayrı gün sayıları belirleyip onaylayın. Varsayılan `0` süresiz saklar. Otomatik temizlik her dakika kayıt türü başına en fazla 2.000 satır işler. Açık alarmlar, bunların teslimleri, bekleyen bildirimlere bağlı alarmlar ve devam eden işlemler korunur. Alarm silinirse daha uzun saklanan teslimin alarm bağlantısı kaldırılır.

**Çıkarılan ajanlar** bölümünde arşiv adını numarasıyla birlikte yazarak yalnızca o ajanın merkezdeki arşivini kalıcı olarak silebilirsiniz. Bekleyen teslim veya bakım varsa işlem durur. Denetim olayları kendi saklama ayarına bağlıdır. Ayrı yedekler ve hedef makine değişmez. Önce güncel yedeği kontrol edin.

Önizlenen bayt sayısı mesajların toplamıdır. SQLite boşalan sayfaları yeniden kullanabilir, dosya boyutu hemen küçülmeyebilir. Bu işlem fiziksel güvenli silme sağlamaz. Merkez otomatik olarak [VACUUM](https://www.sqlite.org/lang_vacuum.html) çalıştırmaz. Disk kapasitesini ve yedek saklama süresini ayrıca izleyin.

### Mesaj maskeleme

Yeni kurulumda parola ve erişim anahtarı maskelemesi açıktır. Kayıtlı ajanı olan bir merkezi yükselttiğinizde ilk ayarlar kapalı gelir. Önceden kaydedilmiş ayarlar sonraki güncellemelerde korunur.

- **Parolalar ve erişim anahtarları** yaygın `password`, `parola`, `şifre`, `token`, `access_token`, `api_key`, `client_secret` ve `Authorization` alanlarını, Bearer ve Basic değerlerini ve bağlantı adreslerindeki kullanıcı bilgilerini hedefler. `DB_PASSWORD`, `spring.datasource.password` ve `dbPassword` gibi adları, Cookie başlıklarını, JWT, AWS anahtar kimlikleri, `mysql -p` değerleri ve aynı mesajdaki PEM özel anahtar bloklarını da gizler. Ayrı kayıtlara bölünen sırlar için kaynakta maskeleme kullanın.
- **E-posta adresleri** seçeneği yaygın e-posta biçimlerini gizler. **Ek alan adları** bölümüne örneğin `customer_id, session_id` yazın. En fazla 16 alan seçilebilir. Alan adlarında büyük ve küçük harf ayrımı yapılmaz.
- Uydurma bir logla **Maskelemeyi dene** seçin. Örnek sunucuya gönderilir, arşive yazılmaz. Örneğin iki seçenek de açıksa `ERROR token=ornek user=ada@example.org` mesajı `ERROR token=*** user=***` olur. Sonucu kontrol edip **Maskelemeyi kaydet** düğmesine basın.

Seviye ve kurallar, merkezde gelen özgün mesajla değerlendirilir. Arşivde, canlı akışta, aramada ve yeni alarm metninde maskelenmiş sonuç kullanılır. Aynı kaynakta maskelendikten sonra aynı görünen hatalar tek alarmda gruplanabilir. Ayarı kapatmak gizlenen değerleri geri getirmez. Daha önce kaydedilmiş loglar, alarmlar, kaynak bilgileri ve yedekler değişmez.

Maskeleme, `alan=değer`, `alan: değer` ve JSON içindeki metin alanları gibi bilinen yazım biçimlerini tarar. Serbest metindeki her sırrı, kodlanmış değerleri veya her kişisel veriyi bulamaz. Kaynak uygulamanın hassas veri yazmasını önleyin ve kendi log biçimlerinizi sınayın. [OWASP günlükleme rehberi](https://cheatsheetseries.owasp.org/cheatsheets/Logging_Cheat_Sheet.html#data-to-exclude) hangi verilerin günlüklerden çıkarılacağını değerlendirmenize yardımcı olur.

### Diğer sınırlar

- Merkezdeki `/var/lib/logscope/logscope.db` dosyası envanteri, izleme tercihlerini, arşivi ve alarmları saklar. Veritabanını, yedekleri, paneli ve yönetici hesabını koruyun. Demo verileri bu dosyaya yazılmaz.
- Merkez ve ajan saatlerini eşitleyin. [Yerel log kuyruğu](#yerel-log-kuyruğu) yalnızca ajanın okuyup kaydettiği paketleri korur. Kaynakların kendi saklama süresini beklenen kesintilere ve yoğunluğa göre ayarlayın.
- Ajan bir kaynağı tur başına en çok bir saatlik aralıklarla ve iki saniyelik gecikme payıyla okur. 2 MiB sınırını geçen satırlar kısaltılıp `[uzun satır kesildi]` ile işaretlenir. Ajan sonraki satırları okumaya devam eder. Kubernetes’te yalnızca önceki konteynerin eksik logları (HTTP 400 veya 404) atlanır. Okuma sorunlarında yeniden denenir. Hata sonraki eşitlemede panelde gösterilir.
- Yalnızca dosyaya yazan uygulamalar ve `docker logs` üzerinden okunamayan [log sürücüleri](https://docs.docker.com/engine/logging/) ek yapılandırma gerektirir.
- Merkez, birden çok kullanıcı ve tek SQLite veritabanıyla çalışır. Büyük hacimdeki arama süresi ve yazma kapasitesi hedef ortamda ölçülmelidir.

### Yedek ve anahtar yenileme

Merkez çalışırken `logscope-server -db /var/lib/logscope/logscope.db -backup /korumalı/dizin` komutunu veritabanını okuyabilen bir hesapla çalıştırın. Dizin önceden var olmalıdır. Yeni bir dosya yolu da verebilirsiniz. SQLite çevrimiçi yedekleme arayüzü WAL içindeki tamamlanmış yazmaları da alır. İnceleme sırasında uygulama açılmaz. Bütünlük ve yabancı anahtar kontrolleri başarılı olunca `0600` izinli yeni bir dosya yayımlanır. Var olan dosyanın üzerine yazılmaz. Anahtar ve sertifikaları ayrıca koruyun.

Paketle kurulan sistem servisinde her gece 03.15 ile 03.25 arasında yedek almak için aşağıdaki birimleri isteğe bağlı etkinleştirin.

```bash
sudo install -m 0644 logscope-backup.service logscope-backup.timer /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl start logscope-backup.service
sudo journalctl -u logscope-backup.service -n 8
sudo systemctl enable --now logscope-backup.timer
sudo systemctl list-timers logscope-backup.timer
```

Çıktı `/var/lib/logscope-backups` altındadır. Zamanlayıcı merkezin açık olmasını gerektirir. Yedekleri başka bir depoya taşıyıp kurumunuzun saklama politikasını uygulayın. Eski yedekler otomatik silinmez. Disk alanını izleyin. Ayda bir kez ağ bağlantısı kapalı ayrı bir deneme ortamına veritabanını, ayrı saklanan anahtarı ve aynı sürüm paketi geri yükleyin. Merkezde oturum açıp bir ajanı, bir takip seçimini ve bilinen bir arşiv kaydını kontrol edin. Deneme kopyasını canlı ajanlara ve bildirim hedeflerine bağlamayın.


Etkin veritabanının tutarlı bir kopyasını almak için merkezde SQLite CLI ile çalıştırın. Yedek konumunda boş alan olduğundan emin olun.

```bash
sudo install -d -m 0700 /var/backups/logscope
backup="/var/backups/logscope/$(date +%Y%m%d-%H%M%S).db"
sudo sqlite3 /var/lib/logscope/logscope.db ".backup '$backup'"
sudo sqlite3 "$backup" 'PRAGMA integrity_check;'
```

**Bildirim ve iki adımlı giriş yedeği** için veritabanı yanındaki `logscope.db.notifications.key` dosyasını da ayrı, korumalı bir konumda saklayın. Merkez, kanal bilgilerini ve doğrulama anahtarlarını bu dosyayla şifreler. Dosya kaybolursa doğrulama uygulaması kodları da denetlenemez. Anahtarın izni `0600` olmalı, dosyayı merkez servis hesabı okuyabilmelidir. Yedekten dönüşte anahtarı geri yüklenen veritabanının tam adına `.notifications.key` eklenmiş konuma geri koyun. Anahtar okunamıyorsa loglar alınır, dış gönderimler durur. Merkez yeniden başlatıldıktan sonra bekleyen bildirimler devam eder. Deneme amaçlı geri yüklemede dış erişimi önce sınırlayın.

Ajan anahtarı kaybolursa ajan ayrıntısında **Anahtarı yenile** seçin. Eski anahtar geçersiz olur. İlgili makinede `sudoedit /etc/logscope/agent.env` ile `LOGSCOPE_TOKEN` değerini değiştirin ve `sudo systemctl restart logscope-agent` çalıştırın. Merkez parolası `/etc/logscope/server.env` içindedir. Bu iki dosya yalnızca root tarafından okunmalıdır.

Güncelleme öncesi yedek alın. Yeni paketten yalnızca o makinedeki bileşenin ikili dosyasını `sudo install -m 0755 ./logscope-agent /usr/local/bin/logscope-agent` veya `sudo install -m 0755 ./logscope-server /usr/local/bin/logscope-server` ile değiştirin. İlgili systemd birimini yeniden başlatın. Birim veya şema değişen sürümlerde ayrıca geçiş notlarını izleyin.

## 6. Kaynak koddan derleme

Kaynak dizininde Linux, Go 1.26.12 veya üzeri, Node.js 22.12 veya üzeri ve npm gerekir. Web paneli ve iki mimarinin ajanları sunucu ikilisine gömülür. SSH desteği için sunucuyu aşağıdaki betikle derleyin.

```bash
./scripts/build.sh
./bin/logscope-server -demo
```

### Yerel ağda HTTPS ve SSH ile deneme

Geliştirme makinesinde yapılandırılmış bir `mkcert` otoritesi, OpenSSL ve `ip` komutu varsa aşağıdaki örnekteki adresi kendi ağ IP adresinizle değiştirin.

```bash
./scripts/start-lan.sh 192.0.2.10 18443
```

Merkez `0.0.0.0:18443` üzerinde çalışır. Örnekte panel adresi `https://192.0.2.10:18443/#install` olur. İlk açılışta rastgele yönetici parolası `.runtime/admin-password` dosyasına, veriler `.runtime/logscope.db` dosyasına yazılır. Yalnızca bu makinede `cat .runtime/admin-password` ile parolayı okuyun. Bu dizini paylaşmayın. Betik bir sistem servisi kurmaz. Aynı komutla yeniden başlatıldığında kayıtlar korunur. Başka bir tarayıcıdan bağlanacaksanız açık CA sertifikasının güvenilir olması gerekir.

### Yalnızca yerel deneme

Sistem servisi kurmadan gerçek yerel veritabanıyla çalıştırmak için demoyu kapatın ve ilk terminalde şu komutları uygulayın.

```bash
read -rsp 'Yönetici parolası: ' LOGSCOPE_PASSWORD
printf '\n'
LOGSCOPE_PASSWORD="$LOGSCOPE_PASSWORD" ./bin/logscope-server -db ./logscope.db
unset LOGSCOPE_PASSWORD
```

Panelden anahtar aldıktan sonra ikinci terminalde çalıştırın. Docker erişimi olmayan makinelerde komuta `-no-docker` ekleyin. Yalnızca kullanıcı oturumundaki systemd birimleri için `-user` seçebilirsiniz.

```bash
read -rsp 'Ajan anahtarı: ' LOGSCOPE_TOKEN
printf '\n'
LOGSCOPE_TOKEN="$LOGSCOPE_TOKEN" ./bin/logscope-agent -server http://127.0.0.1:8080
unset LOGSCOPE_TOKEN
```

Derlemeden sonra test ve paketleme komutları aşağıdadır. Tarayıcı testi kurulu Chrome kullanır. Ayrı sistem testi [pilot rehberinde](docs/PILOT.md) açıklanmıştır.

```bash
go test -race ./...
python3 -IB deploy/test_kubernetes_access.py
go vet ./...
npm --prefix web test
./scripts/package.sh
```

Paketleme betiği `release/` altında iki mimari için arşiv ve SHA-256 doğrulama dosyaları üretir. Derleme ve paketleme betikleri sistem servisi kurmaz.
