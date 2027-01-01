# Logscope kurulumu

[Logscope](../README.md) · [Kurulum](KURULUM.md) · [İşletim](ISLETIM.md) · [Sorun giderme](SORUN-GIDERME.md) · [API](API.md)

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

Tam alan adlarında HTTPS yanıtı bir yıllık HSTS içerir. [HSTS kuralı](https://www.rfc-editor.org/rfc/rfc6797.html#section-8.3) aynı DNS adının bütün portlarına uygulanır. Başka bir portta yalnız HTTP sunan uygulama tarayıcıdan açılamayabilir. Merkez için ayrı bir DNS adı kullanın. Vekil arkasında yalnızca denetlediğiniz vekilleri `LOGSCOPE_TRUSTED_PROXIES` ile virgülle ayrılmış IP veya CIDR olarak belirtin. Vekilde istemci adresini doğru yazdırın. Varsayılan ayarda `X-Forwarded-For` kullanılmaz.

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

### Mevcut systemd paketini güncelleme

Önce [veritabanı yedeği ve ayrı bildirim anahtarını](ISLETIM.md#yedek-ve-anahtar-yenileme) doğrulayın. Önceki ikiliyi ve birimleri saklayın. Aşağıdaki adımlar `install-server.sh` ile kurulan sunucu içindir. Özel birim ve TLS ayarlarını `systemctl cat logscope-server.service` ile karşılaştırın. Yerel özelleştirmeleri `systemctl edit logscope-server.service` ile ek yapılandırmaya taşıyın. Doğrulanmış Linux paketini açtığınız dizinde bakım sırasında çalıştırın.

```bash
set -eu
sudo systemctl stop logscope-server.service
sudo install -m 0755 logscope-server /usr/local/bin/logscope-server
sudo install -m 0644 logscope-server.service /etc/systemd/system/
sudo install -m 0644 logscope-backup.service logscope-backup.timer /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl start logscope-server.service
sudo systemctl is-active logscope-server.service
sudo systemctl list-timers --all logscope-backup.timer
```

`/etc/logscope/server.env`, sertifikalar ve ek yapılandırmalar korunur. Zamanlayıcının etkinlik tercihi değişmez. `/healthz` yanıtını, ajanları ve izlenen kaynakları doğrulayın. Günlük yedekleme açıksa `sudo systemctl start logscope-backup.service` ile deneyip **Veri koruma** ekranında son doğrulama zamanına bakın.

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

**Grup değişikliği geçmişi de etkiler.** Bir ajan aynı anda yalnızca bir gruptadır. Başka bir müşteriye taşımak için önce eski gruptan çıkarıp kaydedin. Yeni gruptakiler bu ajanın saklanan eski kayıtlarını da görebilir. Önceki müşterinin kayıtları paylaşılmamalıysa yeni bir ajan kimliği kullanın. Gruba bağlı [bildirim kuralları](ISLETIM.md#bildirim-yönlendirme) güncel üyeliği kullanır. Doğrudan ajan veya kaynak seçen kurallar aynı kaydı takip eder. Bir ajanı taşımadan önce kanal kapsamlarını kontrol edin.

Kalem simgesinden rol, grup üyeliği ve parola değiştirilebilir. **Hesap etkin** işaretini kaldırmak girişi kapatır. Kullanıcı düzenlendiğinde o kullanıcının, ajan atamaları değiştiğinde ilgili grup üyelerinin oturumları ve canlı akışları kapanır. Yalnızca devre dışı kullanıcılar ve üyesi ya da ajanı olmayan gruplar silinebilir. Kendi yetkinizi panelden değiştiremezsiniz.

**Erişim yönetimine geçiş** için merkez veritabanını ve bildirim anahtarını yedekleyin. Yalnızca merkez sunucuyu güncellemeniz yeterlidir. İlk açılışta erişim ve denetim tabloları eklenir. Kurulum yöneticisi `LOGSCOPE_PASSWORD` ile çalışır ve panelden silinemez. Diğer hesaplar, [Argon2id ile türetilen parola özetleri](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html) ve üyelikleriyle birlikte SQLite yedeğine dahildir. Eski bir yedeğe döndüğünüzde erişim izinlerini ve devre dışı hesapları tekrar kontrol edin.

![Örnek hesaplarla müşteri grupları, grupsuz ajanlar ve kullanıcı yetkileri](access.png)

### İki adımlı giriş

**Hesabım → İki adımlı doğrulama** ekranında parolanızı doğrulayın. Anahtarı doğrulama uygulamasına zamana dayalı hesap olarak ekleyin. Beş dakika içinde altı haneli kodla onaylayın. Tek kullanımlık kurtarma kodunu ayrı, güvenli bir yere kaydedin. Telefon kaybolursa giriş sırasında parola ile birlikte bu kodu girin. Kurtarma doğrulamayı kapatır. Yeniden kurulum yapın. Doğrulama ayarı değişince diğer oturumlar kapanır. Sistem saatlerinin eşit olduğundan emin olun.

Aynı kullanıcı adı ve aynı istemci IP adresi için altıncı başarısız denemeden itibaren bekleme süresi 15 saniyeden başlayıp 16 dakikaya kadar çıkar. IP başına dakikada sekiz başarısız giriş sınırı da geçerlidir. Aynı dış IP’yi paylaşan istemciler bu sınırı birlikte kullanır. Ters vekil arkasında gerçek istemci adresini yalnızca güvenilir vekiller üzerinden iletin.

Farklı adreslerden aynı hesabı hedefleyen denemelere [ek bir sınır](API.md#panel-oturumu) uygulanır. Tanınmayan adreslerden beş dakika içinde toplam 12 başarısız denemeden sonra yeni bir adresten giriş gecikebilir. Başarılı giriş yaptığınız son sekiz IP en çok 30 gün bu ek sınırın dışında kalır. Merkez yeniden başladığında bu bilgiler silinir. Hem cihazı hem kurtarma kodunu kaybettiyseniz [hesap kurtarma adımlarını](SORUN-GIDERME.md#hesap-kurtarma) izleyin.

### Denetim günlüğü

Yönetici hesabıyla **Erişim yönetimi → Denetim günlüğü** yolunu izleyin veya panelde `/#audit` adresini açın. Telefonda erişim sayfasındaki saat simgesine dokunun. Kullanıcı, hedef adı veya bağlantı IP’siyle arayın. İşlem türü, sonuç ve tarih aralığını birlikte seçebilirsiniz. Bir satırı açtığınızda kullanıcının işlem anındaki rolünü, ilgili kayıt numaralarını ve varsa değişiklik özetini görürsünüz.

- **Oturum ve yetki** kayıtları başarılı girişleri, hatalı parola veya hesapla yapılan denemeleri, açık oturumdan çıkışları, parola değişikliklerini ve yetki retlerini gösterir. Başarısız girişte kullanıcı adı kaydedilmez. IP, merkeze doğrudan bağlanan istemcinin veya ters vekilin adresidir.
- **Yönetim** kayıtları hesap ve müşteri grubu değişikliklerini, ajan kaydını, anahtar yenilemeyi, takip ve alarm ayarlarını, elle alarm çözümünü, bildirim kanallarını ve yönlendirmeyi, yerel model seçimini ve veri koruma işlemlerini kapsar. Bildirim denemesinde başarı, isteğin sıraya alındığını gösterir. Teslim durumunu **Bildirimler** ekranında kontrol edin.
- **Kurulum ve bakım** sırasında sonuç önce **Sürüyor** görünür. **Doğrulanamadı** veya **Yarıda kaldı** sonucunda işlemi tekrarlamadan önce hedefteki servisi kontrol edin.

Günlük, merkez güncellendiği andan itibaren oluşur. Eski işlemler sonradan eklenmez. Parolalar, oturum çerezleri, ajan anahtarları, kanal adresleri, kural metinleri ve log içerikleri günlüğe kopyalanmaz. Kullanıcı, grup, ajan ve kaynak adları göründüğü için bu alanlarda gizli bilgi kullanmayın.

**Saklama** — Kayıtlar merkezi SQLite yedeğine dahildir. Hesap silmek veya log arşivini temizlemek bu geçmişi silmez. Varsayılan süre sınırsızdır. Yönetici [geçmiş saklama sürelerini](ISLETIM.md#saklama-ve-temizlik) ayarlayabilir. Günlük kayıtları panelden tek tek değiştirilemez. Veritabanı dosyasına yazma yetkisi olan biri geçmişi değiştirebilir. Yedeklerin erişimini sınırlandırın ve disk kullanımını izleyin. Paylaşılan demoda günlük kapalıdır.

![Örnek işlem geçmişinde kaynak takibi, kullanıcı ve grup değişiklikleri ile yetki reddi](audit.png)

## 3. Linux ajanını bağlama

### Panelden SSH ile kurulum

![Linux ajanı için SSH bağlantısı ve isteğe bağlı Docker ve NVIDIA erişimi](ssh-install.png)

Hedefte Linux amd64 veya arm64, glibc (`libdl.so.2` dahil), systemd, journald, SSH ile parola veya özel anahtar girişi, Bash, tar, flock, useradd ve `systemd-journal` grubu gerekir. Merkez hedefin SSH portuna, hedef de merkezin HTTPS portuna erişebilmelidir. SSH hesabı root olmalı veya terminal gerektirmeden [sudo](https://manpages.debian.org/trixie/sudo/sudo.8.en.html) çalıştırabilmelidir. Parola ile girişte sudo aynı parolayı kullanır. Anahtar ile girişte farklı bir sudo parolası verebilirsiniz. İki durumda da parolasız sudo desteklenir. Etkileşimli ikinci faktör gerektiren SSH sunucuları için elle kurulum yolunu kullanın.

1. HTTPS yönetici panelinde **Ajan kur** seçin. Hedef IP adresini, SSH portunu (varsayılan `22`), kullanıcı adını ve SSH giriş yöntemini seçin. Parola kullanıyorsanız SSH parolanızı girin. **Özel anahtar** ile OpenSSH veya PEM dosyasını seçin (en fazla 32 KiB). Gerekirse anahtarın açılış parolasını ve sudo parolasını ayrı alanlara girin. **Merkez API** adresini kontrol edin.
2. **Docker konteynerlerini de getir** için Docker CLI, standart soket ve `docker` grubu gerekir. Bu seçenek ajana root düzeyinde yetki verir. NVIDIA sürücüsü ve NVML ya da `nvidia-smi` kuruluysa **NVIDIA GPU ölçümlerini etkinleştir** seçeneğiyle GPU aygıtlarına erişim verebilirsiniz. İki izin birbirinden bağımsızdır ve varsayılan olarak kapalıdır. CPU, RAM ve disk ölçümleri otomatik başlar.
3. **SSH kimliğini al** ile yalnızca IP ve port merkeze gönderilir. Gösterilen SHA-256 parmak izini güvenilir bir kanaldan doğrulayın. Örneğin hedef sistemin konsolunda aşağıdaki komutla kayıtlı sunucu anahtarlarını listeleyin.
4. Eşleşiyorsa **Doğrula ve kur** seçin. Merkez [sunucu anahtarını](https://pkg.go.dev/golang.org/x/crypto/ssh#HostKeyCallback) tekrar kontrol eder. Anahtar değiştiyse SSH kimlik doğrulamasından önce durur. Özel anahtar yalnızca onay adımında HTTPS ile merkeze iletilir ve bellekte kullanılır. Merkez anahtarı, anahtar parolasını ve sudo parolasını kaydetmez. Vekil katmanında istek gövdelerini kaydetmeyin. Merkez SSH parolasını veritabanına veya uygulama günlüklerine yazmaz.
5. Merkez mimariye uygun ajanı kendi paketinden aktarır, hedefin HTTPS erişimini sınar ve `logscope-agent.service` birimini etkinleştirir. IP adresini ajan adı olarak kullanır. Aynı makinedeki mevcut kurulumu değiştirmez.
6. Servisler merkeze gelince ajan ekranı otomatik açılır. **Servisler**, **Docker** veya izin verdiğiniz **Kubernetes** sekmesinde ilgili kaynağın yanındaki **Takip et** düğmesine basın. Yeni kayıtlar **Log arşivi** bölümünde, hatalar **Alarmlar** bölümünde görünür.

```bash
for key in /etc/ssh/ssh_host_*_key.pub; do
  ssh-keygen -l -E sha256 -f "$key"
done
```

Ajan oturum açamayan ayrı bir `logscope-agent` sistem hesabıyla çalışır. SSH parolası yerine sonraki bağlantılarda yalnızca makineye ait bir ajan anahtarı kullanır. Anahtar hedefte `/etc/logscope/agent.env` içinde, merkezde özet olarak tutulur. Paneli kapatsanız da başlatılmış kurulum sürer. Kurulum sonrası yaklaşık 40 saniyede servis listesi gelmezse **Envanter bekleniyor** görünür. Panel otomatik yenileniyorsa ilk servis listesi geldiğinde bekleme penceresi kapanır ve doğru ajan açılır. Durumu **Ajanlar** ekranından ve aşağıdaki komutlarla da kontrol edebilirsiniz.

### Ajan yönetimi

HTTPS panelinde **Ajanlar → makine → Ajanı yönet** yolunu açın. Son envanter zamanını, bildirilen paket özetini ve son on bakım işlemini buradan görebilirsiniz. Eski ajanlar ilk güncellemeye kadar sürüm bilgisi göndermez. Merkezi yükseltmek mevcut ajanları kendiliğinden güncellemez.

![Test makinesinde ajan izinleri ve örnek NVIDIA sürüm uyuşmazlığı](maintenance.png)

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

SSH kullanan işlemlerde [kurulumdaki](#panelden-ssh-ile-kurulum) kimlik kontrolünü tekrarlayın. Yeni kurulumlarda IP, port ve SSH parmak izi saklanır. Eski kayıtlarda IP biçimindeki ajan adı kullanılır veya adresi siz girersiniz. İlk başarılı bakımda bağlantı bilgileri sabitlenir. Kullanıcı adı, SSH özel anahtarı ve parolalar saklanmaz. Kayıtlı parmak izi değişirse işlem durur.

Makinedeki standart `logscope-agent` hesabı ve root tarafından korunan `/etc/logscope/agent.env` gerekir. Merkez adresi ve ajan anahtarı doğrulanamazsa dosyalara dokunulmaz. Anahtar kaybolduysa [anahtarı yenileyin](ISLETIM.md#yedek-ve-anahtar-yenileme) ve hedefteki ayarı düzeltin. Onarım Docker veya NVIDIA için yeni bir izin istemez. Mevcut Docker seçimi açıksa eksik Docker grup ayarını geri kurar.

Güncelleme ve onarım mevcut kaynak seçimlerini ve okuma konumunu korur. Servis yeniden başlatılamazsa önceki dosyalara dönüş denenir. Yeni süreç beklenen sürümle servis listesini yaklaşık 40 saniye içinde göndermezse **Doğrulanamadı** görünür. Bu durumda hedefte `sudo systemctl status logscope-agent` ve `sudo journalctl -u logscope-agent -n 50` ile durumu kontrol edin. Pencereyi kapatmak işlemi iptal etmez.

Kaldırılan kayıtları **Ajanlar → Bağlantı durumu → Kaldırılanlar** filtresinden açabilirsiniz. Geçmiş loglar ve ölçümler kendi saklama sürelerine tabidir. Açık log alarmları korunur. Sağlık alarmları takip durduruldu olarak kapatılır. Aynı adla yeni kurulum ayrı bir kayıt ve anahtar oluşturur. İzlenecek kaynakları yeniden seçin.

[GPU, Docker ve ajan anahtarı sorunlarını inceleyin](SORUN-GIDERME.md#ajan-izinleri-ve-bağlantı).

### İmzalı ajan güncellemesi

Varsayılan paketler imzasızdır. İmza zorunluluğunu önce tek bir deneme makinesinde açın. Derleme ve hedef makinede [OpenSSL 3 ve Ed25519](https://docs.openssl.org/3.0/man1/openssl-pkeyutl/) desteği gerekir. Ajan anahtarı merkeze kayıt içindir. İmzalama anahtarı ayrı tutulur.

Güvenilen derleme makinesinde anahtar çiftini **bir kez**, projenin dışında oluşturun. Aşağıdaki örnek mevcut dizinin üzerine yazmaz. Özel anahtarı korumalı ve yedeklenmiş bir konumda saklayın. Üretim merkezine veya ajanlara kopyalamayın.

```bash
(
  set -eu
  umask 077
  keys="$HOME/logscope-signing"
  mkdir -m 700 "$keys"
  openssl genpkey -algorithm ED25519 -out "$keys/agent.pem"
  openssl pkey -in "$keys/agent.pem" -pubout -out "$keys/agent-signing.pub"
  sha256sum "$keys/agent-signing.pub"
)
```

Her sürümde proje kökünden `LOGSCOPE_AGENT_SIGNING_KEY="$HOME/logscope-signing/agent.pem" ./scripts/package.sh` çalıştırın. Her iki mimarinin paketi `logscope-agent.sig` içerir. Bu sürümün merkezini kurun. Önce imzalı yükseltme ve geri dönüş paketlerini sınayın. Açılmış paket dizininde `./verify-agent.sh "$HOME/logscope-signing/agent-signing.pub"` komutu doğru dosyada sıfırla çıkmalıdır.

Hedefte yalnızca açık anahtarı ayrı, güvenilen bir kanaldan alın. `sha256sum agent-signing.pub` çıktısını derleme makinesindeki değerle karşılaştırın. Eşleşiyorsa şu komutlarla yerleştirin.

```bash
sudo install -d -m 0700 -o root -g root /etc/logscope &&
  sudo install -m 0600 -o root -g root agent-signing.pub /etc/logscope/agent-signing.pub
```

Bu dosya bulunduğu sürece kurulum, güncelleme ve onarım yeni ajanı çalıştırmadan önce imzayı doğrular. Eksik imza, farklı anahtar, bozuk paket veya doğrulama hatasında çalışan servise dokunulmaz. Hata halinde güvenilen anahtarla imzalanmış paketi yeniden sağlayın. Anahtar değişiminde yeni açık anahtarı aynı şekilde ayrıca doğrulayın. Dosya bulunmayan makineler imzasız güncelleme kabul eder.

İmza yalnızca ajan ikili dosyasını kapsar. Sürüm düşürmeyi engellemez. SSH parmak izini, merkezin güvenilirliğini ve kurulum betiklerinin geldiği arşivi ayrıca kontrol edin. Eski merkezler imza kontrolü içermediğinden bu kuralı uygulayamaz.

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

Yeni kurulumda NVIDIA ölçümleri için `sudo ./install-agent.sh --nvidia` kullanın. İki seçenek birlikte verilebilir. Mevcut ajanlarda [sistem ölçümleri](ISLETIM.md#sistem-ölçümleri) bölümündeki yükseltme adımlarını izleyin.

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

![Ajan ayrıntısında bekleyen kayıtlar, kullanılan alan ve son bildirim](agent-queue.png)

- Ajan ayrıntısında **Yerel log kuyruğu** satırı bekleyen kayıt ve paket sayısını, kullanılan alanı, en eski paketin zamanını ve son bildirim zamanını gösterir. Sayılar eşitleme başında ölçülür. Bağlantı yokken merkezde son bilinen değer kalır. Boş okuma aralıkları da birer paket olabilir.
- Varsayılan sınır ajan başına **128 MiB** şifreli paket verisidir. SQLite dosyaları ve işlem günlükleri için ayrıca boş yer gerekir. Paket sığmazsa onaysız veriler silinmez. Yer açılınca okuma son tamamlanan aralıktan devam eder. Ajanın henüz okuyamadığı satırlar bu sırada kaynaktan silinirse kurtarılamaz.
- Aktarım kaynak başına sıralıdır. Sunucu onayı kaybolursa tekrar gönderilen kayıtların kimliği kontrol edilir. Servis loglarında son journald imleci bulunamazsa ajan zaman aralığına döner. Aynı isimli veya aynı Compose servisine ait yeni konteynere geçmeden önce önceki konteynerin bekleyen paketleri aktarılır.
- **Takibi bırak** seçeneği sunucudaki takibi derhal kapatır. Ajan yeni listeyi aldığında o takibin gönderilmemiş paketlerini temizler. Tekrar başlatılan takibe eski paketler eklenmez. Veriyi korumak için kapatmadan önce aktarımın bitmesini bekleyin.
- Paketler merkezde maskelenmeden önce `/var/lib/logscope-agent/queue` altında AES-256-GCM ile şifrelenir. `queue.db` ve `queue.key` aynı makinede, `0700` dizinde `0600` izinle tutulur. İkisini de okuyabilen bir kullanıcı özgün kayıtlara erişebilir. Dizini başka ajana taşımayın veya çalışırken anahtarı silmeyin. Panelden ajan kaldırıldığında yerel dizin `/var/lib/logscope-agent-removed.XXXXXXXX/state` altına alınır. Yalnızca root erişebilir. Bekleyen verinin saklama süresini ayrıca yönetin.

- Yeni ajan, merkezle arasındaki saat farkı bir dakikayı aştığında panelde uyarı verir. Zaman eşitlemesini kontrol edin.
- Merkez aynı kaydı üç kez geçersiz olarak işaretlerse ajan yalnızca bu kaydı `queue.db` içindeki `rejected` tablosunda şifreli tutar. Kuyruk özeti sayıyı ve son kaynak numarasını gösterir. Kalan kayıtlar merkez onayından sonra ilerler. Ağ, saat, izin ve tanımsız HTTP hataları kayıt ayırmaz. Bu alan kuyruk limitini veya 64 MiB’ı aşamaz ve en çok 4.096 kayıt tutar. Dolarsa kaynak bekler. Ayrılan kayıtlar kendiliğinden tekrar gönderilmez.

**Elle yükseltme** için paketle gelen yeni `logscope-agent` ikili dosyasını ve `logscope-agent.service` birimini birlikte kurun. Özel birimlerinizi önce yedekleyin. Mevcut CA, Docker ve NVIDIA ek ayarlarını koruyun.

```bash
sudo ./verify-agent.sh &&
  sudo install -m 0755 ./logscope-agent /usr/local/bin/logscope-agent &&
  sudo install -m 0644 ./logscope-agent.service /etc/systemd/system/logscope-agent.service &&
  sudo systemctl daemon-reload &&
  sudo systemctl restart logscope-agent
```

systemd dışında başlatırken ajana özel mutlak yolu `-queue-dir` veya `LOGSCOPE_QUEUE_DIR` ile verin. Dizin belirtilmezse doğrudan aktarım çalışır. Boyut için `-queue-mib` seçeneği 8–4096 arasında tam sayı kabul eder. Örneğin `./logscope-agent -queue-dir "$HOME/.local/state/logscope" -queue-mib 256` komutu mevcut `LOGSCOPE_SERVER` ve `LOGSCOPE_TOKEN` ile çalışır.

[Eski kurulumlarda sertifika hatası](SORUN-GIDERME.md#eski-kurulumlarda-sertifika-hatası)

## 4. Kaynak koddan derleme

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

### Denetim ve paketleme

Linux üzerinde Go için C derleyicisi, Python 3, OpenSSL, Chrome ve önceki bölümdeki derleme araçlarını kullanın. Kaynak kökünde aşağıdaki komutlar çalışır.

```bash
./scripts/check.sh
./scripts/package.sh
```

`check.sh` modül doğrulaması, kabuk sözdizimi, kılavuz bağlantıları, Python testleri, Prettier, TypeScript, panel ve ajan derlemesi, Go vet, staticcheck, govulncheck, yarış denetimi, TLS yenileme ve Playwright testlerini çalıştırır. Test araçları geçici dizine kurulur. Bağımlılık ve açık veritabanı erişimi gerekir. Yerel Chrome yerine kurulu Playwright Chromium kullanmak için `PLAYWRIGHT_CHANNEL=chromium ./scripts/check.sh` çalıştırın. GitHub Actions her gönderimde ve çekme isteğinde aynı betiği `--install-chromium` ile çalıştırır. Bu seçenek CI makinesine tarayıcı ve sistem bağımlılıkları kurar.

Tarayıcı testleri 127.0.0.1 üzerinde 17861–17871 portlarında geçici merkezler açar. Gerçek ortam kontrollerini [pilot rehberinde](PILOT.md) bulabilirsiniz. Paketleme betiği `release/` altında iki mimari için arşiv ve SHA-256 doğrulama dosyaları üretir. Derleme ve paketleme betikleri sistem servisi kurmaz.
