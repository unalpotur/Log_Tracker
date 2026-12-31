# Linux pilotu

## Geliştirme ortamındaki kontroller

Kaynak dizininde `./scripts/build.sh` sonrasında aşağıdaki kontrolleri çalıştırın.

| Komut | Kontrol |
|---|---|
| `go test -race ./...` | Yetki, seçili kaynak, hatalı pakette geri alma, tekrar koruması, yeniden başlatma, alarm gruplama, ayrıştırıcılar ve veri yarışları |
| `go vet ./...` | Go statik denetimleri |
| `npm --prefix web test` | Chrome ile giriş, kayıt, arama, takip, kural, alarm çözümü, klavye, azaltılmış hareket, farklı ekranlar ve otomatik erişilebilirlik taraması |
| `python3 scripts/check-tls.py` | Yerel geçici sertifika, HTTPS ajan bağlantısı, yeniden başlatma, oturum geçersizliği, SQLite yedeği. Python 3, OpenSSL ve systemd kullanıcı oturumu gerekir. |
| `LOGSCOPE_PILOT=1 go test -count=1 -v -run TestLocalPilot ./internal/api` | Geçici systemd kullanıcı servisi ve yerel Docker konteyneri ile uçtan uca kontrol |

Docker pilotu varsayılan olarak zaten yerelde bulunan `postgres:16-alpine` görüntüsünün `/bin/sh` kabuğunu kullanır. Ağ erişimi yoktur ve PostgreSQL başlatılmaz. Farklı bir yerel görüntü için `LOGSCOPE_TEST_IMAGE` tanımlayın. Test, `/bin/sh`, `sleep` ve `echo` gerektirir. Docker görüntüsü çekmez. Geçici isimler `logscope-test-` ile başlar. Bitince yalnızca oluşturduğu iki kaynağı kapatır.

**Yerel sonuç** — Linux amd64 üzerindeki Docker ve kullanıcıya ait journald denemesinde altı temel test kaydı alındı. İki kaynakta iki tekrarlı birer alarm oluştu. Dört ek kayıttan ikisi özel alarm açtı, diğer ikisi istisna olarak arşivlendi. İkinci eşitleme sayıları değiştirmedi. HTTPS denemesi ayrı süreçler ile aynı makinede çalıştı. ARM64 paketi çapraz derlendi. Bu kontroller saha pilotunun tümünü kapsamaz.

## Sanal makinede SSH kurulumu

Debian 12 amd64 üzerinde deneme hesabı ve parola isteyen sudo ile tarayıcıdan kurulum doğrulandı. SSH parmak izi sanal makinenin seri konsoluyla karşılaştırıldı. Merkez, test CA sertifikası üzerinden HTTPS kullandı. Docker olmayan makinede test servisi dahil 118 servis listelendi. İkinci kurulum denemesi mevcut ajanı korudu.

Docker açık ayrı bir denemede 120 servis ve bir konteyner listelendi. Panelden yalnızca test servisi ve test konteyneri izlemeye alındı. Her kaynağın ürettiği bir hata toplam iki ayrı alarm açtı. Sanal makinedeki ajan servisi yeniden başlatıldıktan sonra aynı iki olay iki alarmın da tekrar sayısını artırdı. Bu sayılar test görüntüsüne özgüdür.

Ubuntu 22.04.5 ve systemd 249 ile ayrı bir denemede özel CA kullanılarak SSH üzerinden kurulan ajan 187 servis bildirdi. Takip açılınca test servisinin kayıtları merkeze ulaştı. Aynı ortamda TLS ile kurulan merkez de `/healthz` isteğine başarılı yanıt verdi. Bu sürümde özellikle `systemctl show logscope-agent.service -p Environment` çıktısında `SSL_CERT_FILE=/run/credentials/logscope-agent.service/agent-ca.pem` değerini doğrulayın.

## Ayrı makinelerde kabul testi

Yalnızca ayrılmış test makineleri kullanın. Kritik servislerin durumunu değiştirmeyin. Makinelerin saatlerini eşitleyin. Merkeze güvenilir bir TLS sertifikası kurun ve erişimi test ağıyla sınırlayın.

| Adım | Beklenen sonuç |
|---|---|
| **Ajan kur** ile hedef IP ve portu girin. SSH parmak izini makine konsoluyla karşılaştırın. | İlk istekte yalnızca IP ve port bulunur. Onaydan önce kurulum veya oturum açma başlamaz. |
| Kurulum sonrası ajan ekranına geçin. Aynı makinede tekrar kurulum deneyin. | Ekran ilk servisler geldikten sonra açılır. Yeniden kurulum mevcut ajana ve takiplere dokunmaz. |
| Merkeze iki ajan bağlayın. Birini Docker olmadan kurun. | İki ayrı ajan, makine adı ve son bağlantı zamanı görünür. Docker olmayan makinede servisler listelenir. |
| Her makinede test amaçlı bir kaynak hazırlayın. Takip açılmadan önce örnek satır yazın. | Takip öncesi satır merkezi arşivde görünmez. |
| Bir test servisini ve bir konteyneri seçin. Her birine tek bilgi ve iki aynı hata satırı yazın. | Altı log, iki açık alarm ve her alarmda iki tekrar görülür. |
| Bir alarmı çözün, aynı hatayı bir kez daha üretin. | Eski alarm çözülenlerde kalır ve yeni açık alarm oluşur. |
| Bir bilgi satırındaki kelime için ek kural tanımlayın. | Sonraki eşleşme kural alarmı oluşturur. Geçmiş değişmez. |
| Takibi bırakın. Bir satır yazın, yeniden başlatın ve bir satır daha yazın. | İkinci satır gelir. Takip dışındaki kayıt gelmez. Servis durmaz ve geçmiş korunur. |
| Ajanı ve merkezi ayrı ayrı yeniden başlatın. | Tercihler ve geçmiş korunur. Tarayıcı tekrar giriş ister. |
| Test ajanının merkeze erişimini 90 saniye kesin. Günlükleri kaynakta tutun. | Ajan çevrimdışı görünür. Bağlantı gelince kaynakta kalan test kayıtları tek kez aktarılır. |
| Ajan anahtarını yenileyin. | Eski anahtarla `401` alınır. Yeni anahtarla aktarım sürer. |
| Yedeği izole bir test dizininde açın. | Bütünlük kontrolü `ok` döner. Örnek log, tercih ve alarm sayıları eşleşir. |

## Faz 7 kabul kontrolleri

- `go test -race ./internal/api ./internal/notify` ile eşik sınırını, tekrar gönderimi, kapanışı, sessize almayı, şifreli ayarların geri yüklenmesini, yeniden denemeleri ve kanal erişimlerini doğrulayın.
- Yerel TLS sunucuları Telegram ve webhook isteklerini, doğrudan TLS ve STARTTLS ile e-posta teslimini sınar. Bu kontroller dışarıya mesaj göndermez.
- `npm --prefix web test` ile kural düzenleme, kanal yönetimi, gizli alanlar ve gönderim sonucunun görünürlüğünü sınayın.
- Gerçek kanala geçerken kontrollü bir alıcı belirleyin. Otomatik gönderim kapalıyken tek test gönderin, hem alıcıyı hem panel geçmişini kontrol edin. Gerçek bot veya posta parolasını test dosyalarına yazmayın.

## Faz 8 kabul kontrolleri

1. Geçici bir ajana anahtar oluşturun ve ilk bağlantıyı yapmadan 70 saniye bekleyin. **Bekliyor** görünmeli, alarm açılmamalı.
2. Ajanı bağlayın ve yalnızca test ajanını durdurun. Paneli kapalı tutun. 70 saniye sonra **Alarmlar → Sistem sağlığı** altında tek bağlantı alarmı bulunmalı. Yeniden bağlanınca **Kapananlar** bölümünde aynı kaydın süresini kontrol edin.
3. Yukarıdaki `TestLocalPilot` geçici kullanıcı servisini ve konteynerini durdurur. İki sağlık alarmı oluşmalı. Aynı birim ve konteyner yeniden çalışmaya başlayınca iki sağlık alarmı otomatik kapanmalı, önceki log alarmları açık kalmalı.
4. Test kaynağının sağlık denetimini kapatıp log göndermeyi sürdürün. Yeni log görünmeli. Açık kesinti varsa **İzleme durduruldu** olarak kapanmalı ve iyileşme bildirimi gönderilmemeli.
5. `go test -race ./internal/api ./internal/notify` ile bekleyen eski bildirimlerin korunmasını, geçersiz envanteri, mükerrerliği ve kanal içeriklerini denetleyin. `npm --prefix web test -- health.spec.ts` ile sağlık filtrelerini, ayarları ve açık ayrıntı penceresindeki iyileşmeyi doğrulayın.

## Faz 9 kabul kontrolleri

1. `go test -count=1 -run '^TestRule' ./internal/api` ile koşul gruplarını, istisna önceliğini, eşik sayımını, parçalı paketleri, önceki sürümden geçişi ve hatalı pakette geri almayı sınayın.
2. `npm --prefix web test -- rules.spec.ts` ile geçersiz regex sonrasında odağın ilgili alana döndüğünü, örneklerin yazılmadığını ve kaydedilen kuralın yalnızca seçilen kaynağa uygulandığını kontrol edin.
3. `TestLocalPilot` sırasında her iki kaynak için `INFO checkout status=502` birer özel alarm açmalı. `ERROR checkout status=502 healthcheck` arşive girmeli ve hiçbir alarm açmamalı. Kaynaklar durunca ayrı sağlık alarmları oluşmalı.
4. Test kaynağında **Yalnızca eşleşenler** modunu seçin. **Kuralı dene** ile grup dışı bir hatayı ve istisna metni içeren bir `FATAL` satırını kontrol edin. İlki yalnızca arşivlenmeli, ikincisi kritik alarm olarak değerlendirilmelidir.

## Faz 10 kabul kontrolleri

1. `go test -race -count=1 -run '^TestStream' ./internal/api` ile iki eşzamanlı ekranı, filtreleri, geri alınan ve yinelenen paketleri, 253 kaydın sırayla alınmasını, UTF-8 önizlemeyi, oturum sonunu ve sunucu kapanışını doğrulayın.
2. `npm --prefix web test -- live.spec.ts` ile duraklatma sırasında alarm üretimini, bekleyen sayısını, sekmeye dönüşü, filtrelerin arşive taşınmasını, aynı adlı yeni bir konteyneri, klavyeyi ve telefon görünümünü sınayın.
3. Yukarıdaki `TestLocalPilot` sırasında canlı bağlantı ilk aktarımdan önce açılır. Geçici systemd ve Docker kaynaklarındaki altı `logscope-probe` kaydının kimlikleri canlı akışta ve arşivde ters sırayla aynı olmalıdır.
4. Gerçek ağda yoğun bir kaynağı izleyin. Tarayıcı bağlantısını kesip tekrar açın. Ajanın aktardığı yeni kayıtların ekrana geldiğini ve önceki satırların çoğalmadığını denetleyin. Ters vekil varsa boş akışın bir dakikadan uzun süre açık kaldığını ve kontrol iletilerinin toplu gelmediğini doğrulayın.

## Faz 10.1 kabul kontrolleri

1. `go test -race -count=1 -run 'Docker' ./internal/api ./internal/collector` ile eski ajan envanterini, başka ajandaki aynı adı, Compose önceliğini, çakışmaları, kapalı takibi, yinelenen ve gecikmiş paketleri, yeniden başlatma sonrasında geçmişi denetleyin.
2. `npm --prefix web test -- live.spec.ts` ile sabit ID tercihini, aynı canlı akışta devam etmeyi, bekleyen geçiş uyarısını, arşivi, değişiklik geçmişini ve telefonda klavye erişimini doğrulayın.
3. Docker Compose v2 ve yukarıdaki yerel test görüntüsüyle `LOGSCOPE_PILOT=1 go test -count=1 -v -run '^TestDockerReplacementPilot$' ./internal/api` çalıştırın. Test geçici bir `logscope-replace-` projesi açar, yalnızca bu projenin servisini yeniden oluşturur ve proje kaynaklarını kaldırır.

Linux amd64 üzerinde gerçek Compose denemesinde iki farklı konteyner kimliği için tek kaynak ve tek değişiklik kaydedildi. Yeniden oluşturma öncesi hata ile yeni konteynerin ilk hatası arşivlendi. İki log alarmı oluştu, kesinti alarmı açılmadı.

## Faz 11 kabul kontrolleri

1. `go test -race -count=1 -run 'Metric|BundleDeviceAccess' ./...` ile CPU farkı, kullanılabilir RAM, yerel disk seçimi, GPU ayrıştırma, kimlik doğrulaması, envanter kesintisi ve zaman aralığı testlerini çalıştırın. Paket içindeki izinleri sınamak için önce `./scripts/build.sh` çalıştırın.
2. `python3 scripts/check-tls.py` gerçek ajanın gönderdiği ölçümleri HTTPS üzerinden okur. Sunucu yeniden açıldığında aynı ölçümün geçmişte bulunduğunu doğrular.
3. `npm --prefix web test -- metrics.spec.ts install.spec.ts` ile izin seçeneklerini, ajan karşılaştırmasını, %0 kullanım ile eksik veri ayrımını, çoklu GPU seçimini, grafikteki kesintileri, klavyeyi ve 320–1440 piksel ekranları kontrol edin.
4. NVIDIA bulunan test makinesinde `nvidia-smi`, `free -b` ve `df -B1 /` ile panel değerlerini karşılaştırın. Örnekleme anları farklı olabileceği için kapasite ve aygıt numaralarını birebir, değişken kullanımı yakın zamanlı örneklerle kontrol edin.

Linux amd64 denemesinde iki geçici systemd servisi aynı ajanın farklı aygıt izinlerini sınadı. GPU erişimi yokken CPU, RAM ve kök disk okundu. NVIDIA aygıtları açıldığında RTX 3050 üzerinde kullanım, sıcaklık ve 6 GiB toplam GPU belleği de ölçüldü. Çoklu GPU senaryosu örnek verilerle sınandı.

## Veri koruma

Silme deneylerini yalnızca geçici bir test arşivinde, uydurma verilerle yapın. Mevcut bir merkez yükseltilirken yedeği ve bildirim anahtarını koruyun. İlk açılışta otomatik temizliğin kapalı olduğunu ve izleme tercihlerinin değişmediğini kontrol edin.

1. **Log arşivi → Veri koruma** ekranında kimlik bilgileri ve e-posta maskelemesini seçin. Ek alanlara `customer_id` ekleyin. `ERROR token=ornek user=ada@example.org customer_id=42` mesajını deneyin. Üç değer de `***` olmalı. Önizleme arşiv sayısını artırmamalı.
2. Ayarı kaydedin ve aynı örneği test kaynaklarından gönderin. Arşiv, canlı akış ve yeni alarm metnini kontrol edin. Önceki mesajlar korunmalı. Geçici systemd ve Docker pilotu da her iki kaynaktaki deneme anahtarının gizlendiğini denetler.
3. Saklama süresinin iki yanında kalan loglarla önizleme yapın. Onayı iptal edin ve sayının değişmediğini doğrulayın. Önizlemeyi başka bir oturumda kullanmak veya tekrar göndermek silme yapmamalı.
4. Tek grubu onaylayın. Sayıdaki fark ilk gruba eşit olmalı. Yeni log kimliği silinen kimlikleri geçmeli. Bekleyen bildirim, alarm ve takipler korunmalı. Yarım kalmış paketi tekrar gönderince aynı satır iki kez sayılmamalı.
5. Test arşivinde otomatik temizliği açın. Paneli kapatın. Bir dakika sonra yalnızca süresi dolmuş grubun kaldırıldığını ve son temizlik bilgisini kontrol edin. Otomatik temizliği kapatın, merkezi yeniden başlatın ve ayarın korunduğunu doğrulayın.

Yerel tarayıcı denemesinde 10.429 örnek logun 3.839'u süreyi aşmıştı. İptal sonrası kayıt sayısı değişmedi. Elle onaylanan ilk 2.000 log ve zamanlayıcının sildiği 1.839 log sonrasında 6.590 kayıt kaldı. SQLite bütünlük ve dış anahtar kontrolleri geçti.

## Faz 13 kabul kontrolleri

Yalnızca silinebilir bir Linux test makinesinde, ayrı bir HTTPS merkezi ve deneme hesabıyla çalışın.

1. Önceki sürümü kurun. Bir servis için takibi açıp ajan ve kaynak kimliklerini, takip başlangıcını ve okuma konumunu kaydedin. Merkezi yükseltin. Eski ajan envanter göndermeye devam etmeli.
2. **Ajanı yönet → Ajanı güncelle** ile parmak izini makinenin konsolundan doğrulayın. Yanlış kayıtla işlem dosyaları değiştirmemeli. Doğru kayıtta yeni süreç aynı kaynakları ve merkezdeki dosya özetini bildirmeli. Okuma konumu ilerlemeli.
3. Test servisinin yeni dosyayla başlatılmasını engelleyin. İşlem başarısız olmalı. Eski dosyanın SHA-256 özeti ve servisin çalışır durumu korunmalı. Teste özel systemd ayarını geri alın.
4. Servisi durdurup birim dosyasını, ajan dosyasını ve CA sertifikasını yedek bir dizine taşıyın. Ajan hesabını ve `agent.env` dosyasını koruyun. **Ajanı onar** sonrasında `systemctl is-enabled logscope-agent` ve `systemctl is-active logscope-agent` başarılı olmalı. Takip konumu sıfırlanmamalı.
5. Kaldırmayı yanlış ve doğru ajan adıyla deneyin. Onaydan sonra yalnızca standart ajan bileşenleri kalkmalı. Ajan anahtarı reddedilmeli. Önceki kaynak logları erişilebilir kalmalı. Aynı adla yeni kayıtta izleme kapalı başlamalı.
6. Bağlantı kurmamış ayrı bir kayıt için **Yalnızca merkezden çıkar** seçin. SSH isteği yapılmamalı. Ajan listesinde **Kaldırılanlar** filtresini ve işlem geçmişini kontrol edin.

Ubuntu 22.04 amd64 sanal makinesinde önceki sürümden geçiş, hatalı kimlik, systemd başlatma hatasında geri dönüş, eksik dosyaların onarımı, kaldırma ve aynı adla yeniden kurulum denendi. Chrome ile güncelleme, onarım ve kaldırma sonrasında eski arşiv açıldı. Çevrimdışı kayıt seçeneği API ve tarayıcı testlerinde doğrulandı. ARM64 paketi için fiziksel donanım testi bekliyor.

## Faz 12.1 kabul kontrolleri

1. Ayrı bir test merkezinde Faz 13 ajanına bir systemd ve bir Docker takibi ekleyin. Merkezi ve ardından ajanı yükseltin. Bakım geçmişini, kaynak numaralarını ve okuma konumlarını karşılaştırın.
2. **Ajanı yönet → Docker → Kapat** ile konteyner takibini duraklatın. Servis logları ilerlemeli. Sağlık alarmı oluşmamalı. Docker'ı tekrar açtığınızda takip kaldığı yerden sürmeli.
3. **SSH ile anahtarı yenile** işlemini yanlış ve doğru ajan adıyla deneyin. Doğru onaydan sonra HTTPS envanteri gelmeli. Tarayıcıya anahtar dönmemeli. Hatalı envanter, süresi dolan anahtar ve merkez kesintisi senaryolarını `go test ./internal/api -run 'SSHKey|Rotation'` ile doğrulayın.
4. Aygıtı olmayan test makinesinde NVIDIA erişimi açılmamalı. Aygıt görünürlüğü ile sürücü sonucunu ayrı değerlendirin. `python3 scripts/check-tls.py` gerçek makinede tek ölçüm alır.

Ubuntu 22.04 amd64 sanal makinesinde Docker ve SSH işlemleri gerçek servislerle denendi. Aygıt görünürlüğü ve NVML sürüm hatası sanal aygıtlar ve örnek hata çıktısıyla canlandırıldı. Ayrı bir HTTPS ölçümünde yerel RTX 3050 kartı okundu.

## Hacim ve yayın kararı

Pilot formuna makine ve kaynak sayılarını, günlük log hacmini, ortalama ve tepe kayıt hızını, diskteki günlük büyümeyi, en uzun aktarım gecikmesini ve sık kullanılan sorguların p95 süresini yazın. Kayıp veya yinelenen kayıtları kaynak zaman damgası ve kimliğiyle inceleyin. Ölçülen günlük disk büyümesini hedef saklama süresiyle çarpın ve yedek, indeks, WAL ve büyüme payını ayrıca hesaplayın.

Ajanın okuyabileceği veri, journald ve Docker saklama ayarlarıyla sınırlıdır. Yerel kuyruk yalnızca diske yazılmış paketleri korur. Okumadan önce silinen satırların eksiksiz teslim edileceğini varsaymayın. Disk kotası, loglardaki sırlar, erişim yetkileri, geri yükleme süresi ve saklama politikası kararlaştırılmadan üretime geçmeyin.

## Faz 12.2 — GPU sürücüsü ve bakım

1. `go test -race -run 'TestGPU|TestNVML|TestHealthNotifications' ./...` ile NVML sonuçlarını, yedek sorguyu, zaman aşımını, eski veritabanının geçişini ve bildirim kuyruğunu sınayın.
2. `npm --prefix web test -- gpu.spec.ts access.spec.ts metrics.spec.ts` ile ölçüm sürerken bakım uyarısını, erişim kaybını, alarm filtresini ve açık pencerede iyileşmeyi kontrol edin.
3. NVIDIA aygıtı görünen bir test makinesinde `./bin/logscope-agent -nvml-probe` doğrudan NVML sonucunu verir. Kütüphane veya gerekli simgeler eksikse komut başarısız olur. Normal ajan bu durumda `nvidia-smi` ile tekrar dener. `python3 scripts/check-tls.py` ile HTTPS üzerinden ölçüm yöntemini ve sürümleri doğrulayın.
4. Planlı bir sürücü güncellemesinde çalışan modülü ve kurulu NVML sürümünü karşılaştırın. Fark devam ederken bir açık alarm olmalı. Bakım sonrasında gerçek GPU ölçümü ve sürümler eşleştiğinde kapanış bildirimini denetleyin. Sırf test için çalışan işlere müdahale etmeyin.

Linux amd64 üzerinde RTX 3050 ile NVML sorgusu ve systemd aygıt kısıtlamaları denendi. Otomatik testler sürüm uyuşmazlığını ve iyileşmeyi örnek ölçümlerle üretir. Fiziksel arm64 ve planlı sürücü değişimi ayrı saha kontrolleridir.

## Faz 14 — Yerel hata analizi

1. `go test -race -count=1 ./internal/analysis ./internal/api` ile oturum kontrolünü, maskelemeyi, kaynak ve zaman sınırlarını, yönlendirme reddini ve bozuk yanıtları sınayın. Model beklerken merkezin yeni log yazabildiğini kontrol edin.
2. `npm --prefix web test -- analysis.spec.ts` ile demo alarmı ve log ayrıntısında iptal, tekrar deneme, klavye, dar ekran ve erişilebilirlik akışlarını çalıştırın. Tarayıcıdaki yerel model etiketi bu testte örnek bir API yanıtıyla sınanır.
3. [Yerel modeli başlatın](../README.md#yerel-modeli-etkinleştirme). Gerçek model denemesi için aşağıdaki komutu depo kökünden çalıştırın. Test geçici bir arşiv ve örnek bir veritabanı hatası kullanır. Hem log hem alarm yanıtında `engine=ai`, `topic=db_pool` ve maskelenen ek satır beklenir.

```bash
LOGSCOPE_TEST_AI_SOCKET="$PWD/.runtime/analysis/logscope.sock" \
  go test -count=1 -run '^TestAnalysisLocalModelPilot$' -v ./internal/api
```

4. Pilot panelinde bir alarmı açın. İstek öncesi ve sonrasında alarm durumunu ve bildirim geçmişini karşılaştırın. Yalnızca test ortamında modeli durdurup aynı olayı tekrar inceleyin. Kural tabanlı açıklamayı ve model tekrar açılınca yerel analiz sonucunu doğrulayın.

Linux amd64 üzerinde Qwen3.5 2B Q4_K_M ve llama.cpp b11684 ile iki API uç noktası denendi. Ayrı bir test merkezinde Chrome üzerinden gerçek modelle bağlantı havuzu alarmı incelendi. İki ek satır gösterildi, örnek anahtar maskelendi ve alarm açık kaldı. Model kapalıyken kural tabanlı sonuç, model geri geldiğinde aynı merkezden yapay zekâ yanıtı alındı. Bu deneme tüm müşteri loglarındaki doğruluğu ölçmez.

## Faz 14.1 — CUDA, CPU ve model değişimi

1. `go test -race -count=1 ./cmd/ai ./internal/analysis ./internal/api ./deploy` ile bellek eşiklerini, GPU ölçümünü, tek seferlik CPU denemesini, iptali, eşzamanlı işlemleri, eski seçim sürümünü ve model yolu denetimini sınayın. Bu testlerde donanım değişimi ve CUDA hataları canlandırılır.
2. `npm --prefix web test -- analysis-settings.spec.ts analysis.spec.ts` ile klavye, telefon, model değiştirme, eski oturum, demo kısıtları ve geri dönüş gerekçesini kontrol edin. Model yönetimi yanıtları tarayıcı testlerinde örneklenir.
3. [Model yöneticisini başlatın](../README.md#yerel-modeli-etkinleştirme). **Alarmlar → Analiz ayarları** sayfasında Otomatik modda küçük bir modelle deneme yapın. Sonucun aygıtı, süresi ve RAM değerini kontrol edin. GPU kullanıldıysa `nvidia-smi --query-compute-apps=pid,process_name,used_gpu_memory --format=csv` ile model sürecinin GPU belleğini karşılaştırın.
4. **CPU** modunu kaydedin, sayfayı yenileyin ve tekrar deneyin. GPU'da model süreci bulunmamalı. Uygun bir NVIDIA kartı varsa **GPU** modunu da kontrol edin. Denemeler arasında diğer süreçleri durdurmayın.
5. Otomatik modda bilgisayarın RAM'ine sığan, karttaki boş alandan büyük bir yerel model seçin. Bellek uyarısını, CPU sonucunu ve küçük modele dönünce GPU'nun tekrar seçildiğini kontrol edin. Test ortamında model yöneticisini yeniden başlatın ve son tercihin korunduğunu doğrulayın. Yeni analiz yapmadan 90 saniye bekleyip modelin bellekten çıktığını denetleyin.

Linux amd64 üzerinde RTX 3050 6 GB ve llama.cpp b11684 ile Chrome'dan gerçek geçişler denendi. Qwen3.5 2B Q4_K_M GPU'da yaklaşık 1.440 MiB kullandı. Gemma 4 E4B Q4_0 o sırada karttaki boş alana sığmadı ve CPU'da çalıştı. Hız ölçümünde modeli ilk kez yükleyen istekleri hazır model isteklerinden ayrı kaydedin. Fiziksel arm64 ve birden çok gerçek kart saha kontrolü gerektirir.

## Faz 15 — Hesaplar ve müşteri grupları

1. `go test -count=1 -race ./internal/api` ile gruplu ve grupsuz erişimi, doğrudan kimlik isteklerini, sayfalama ve akış konumlarını, oturum iptalini, parola değişimini ve hesap silmeyi doğrulayın.
2. `./scripts/build.sh` sonrasında `python3 scripts/check-tls.py` çalıştırın. Geçici HTTPS merkezinde bir ajanı gruba atayıp ikinci ajanı özel bırakır. Yeniden başlatma sonrasında izleyicinin tek ajanı ve ölçümlerini gördüğünü, yönetim ekranına erişemediğini ve SQLite yedeğinin tutarlılığını kontrol eder.
3. `npm --prefix web test -- accounts.spec.ts maintenance.spec.ts` ile iki tarayıcı oturumunda izleyiciyi operatöre yükseltmeyi, açık akışın kapanmasını ve yeniden girişten sonra takibi başlatmayı deneyin. Dar ekranlarda hem grup hem bakım pencerelerinin genişliğini, klavye odağını ve azaltılmış hareket tercihlerini denetleyin.
4. Gerçek kurulumda yöneticinin eski parolayla girebildiğini ve yükseltmeden önceki ajanların grup ataması yapılmadan paylaşılmadığını doğrulayın. Müşteri atamadan önce arşivdeki geçmişi ve merkezdeki tüm bildirim hedeflerini inceleyin. Onaylı alıcılarla saha denemesini ayrı gerçekleştirin.

## Faz 16 — Denetim günlüğü

1. `go test -race -count=1 -run '^TestAudit' ./internal/api` ile hesap silme ve yeniden başlatma sonrasında rol bilgisini, log temizliğini, filtre ve sayfa sınırlarını, hatalı girişleri ve gizli alanların dışarıda kaldığını doğrulayın. Test, denetim yazımını geçici bir veritabanında engelleyerek diğer değişikliklerin de geri alındığını kontrol eder.
2. `./scripts/build.sh` ardından `python3 scripts/check-tls.py` çalıştırın. Geçici HTTPS merkezinde hesap ve grup kayıtları yeniden başladıktan sonra görünmeli. İzleyicinin erişim reddi SQLite yedeğine girmeli.
3. `npm --prefix web test -- audit.spec.ts` ile yönetici aramasını, tarih filtresini, yüz kayıttan sonraki sayfayı, klavye odağını ve dar ekranları sınayın. İzleyici veya demo oturumunda `/#audit` geçmişi göstermemeli.
4. Ayrılmış bir test makinesinde bakım başlatıldığında işlem önce **Sürüyor** görünmeli. Sonuç aynı satırda güncellenmeli. Otomatik testte bağlantı hatası yerel bir deneme soketiyle üretilir. Gerçek hedef makinedeki kurulum ve izin değişikliklerini ayrı doğrulayın.

## Faz 17 — Planlı bakım

1. `go test -race -count=1 -run '^TestWindow' ./internal/api` ile kapsam, çakışma, giriş yetkileri, Docker değişimi, kalıcı sessize alma, yeniden başlatma ve sıradaki bildirimleri sınayın. Veritabanını beklerken bakım başlarsa merkez gönderime geçmemeli.
2. `LOGSCOPE_PILOT=1 go test -race -count=1 -run '^TestMaintenanceWindowPilot$' -v ./internal/api` bir dakikalık gerçek süreyi bekler. Geçici merkezde aynı hatayı iki kez üretir. Yerel test alıcısı bakım boyunca mesaj almamalı ve bitişten sonra tekrar sayısı iki olan tek açılış almalı. Dışarıya bildirim gönderilmez.
3. `./scripts/build.sh` ardından `python3 scripts/check-tls.py` ile geçici HTTPS merkezini yeniden başlatın. Plan ve bitiş zamanı korunmalı, yetkili izleyici bitişi görebilmeli ve özel nota erişememeli. SQLite yedeği de planı içermeli.
4. `npm --prefix web test -- windows.spec.ts` ile panelden kaynak seçme, ileri tarih, çakışma, iptal, erken bitirme ve geçmişi doğrulayın. Telefon genişliğinde bildirimlerin bitiş zamanı ve işlem düğmeleri erişilebilir olmalı.

## Faz 18 — Bildirim yönlendirme

1. `go test -race -count=1 -run '^TestRouting' ./internal/api` ile üç kanalın önizlemesini ve sıraya giren bildirimleri karşılaştırın. Geçersiz hedefler, tekrar eşleşmeleri, eski sürümler, hesap yetkileri, denetim yazım hatası, grup değişikliği, bakım ve yeniden deneme senaryolarını doğrulayın.
2. `LOGSCOPE_PILOT=1 go test -count=1 -run '^(TestLocalPilot|TestDockerReplacementPilot)$' -v ./internal/api` için yukarıdaki Docker ve systemd pilot koşullarını hazırlayın. Yerel test alıcısı yalnızca seçilen Docker hatasını, systemd özel alarmını ve konteynerin kesinti ile iyileşmesini almalı. Compose yeniden oluşturmasından önceki ve sonraki kayıtlar aynı kaynak kuralına uymalı.
3. `./scripts/build.sh` ve `python3 scripts/check-tls.py` ile geçici HTTPS merkezinde bir gruba ait GPU kuralının yeniden başlatma ve SQLite yedeği sonrasında korunduğunu kontrol edin. İzleyici yönlendirme hedeflerini okuyamamalı.
4. `npm --prefix web test -- routing.spec.ts` ile klavye odağı, dar ekran, iki yönetici oturumunun çakışması, kapsam genişletme onayı ve bakım sırasında mesaj göndermeden önizlemeyi doğrulayın.
5. Sahada kanalın otomatik gönderimini açmadan önce doğru alıcıyı ve müşteri grubunu doğrulayın. **Yönlendirmeyi dene** ile hem eşleşen hem kapsam dışı kalan örnekleri kontrol edin. Dış bağlantı ve gerçek teslimi yalnızca onaylı bir test alıcısıyla ayrıca sınayın.

## Faz 19 — Kalıcı ajan kuyruğu

1. `go test -race -count=1 -run 'TestQueue|TestDiskQueue|TestJournalCursor' ./internal/collector ./internal/api` komutuyla kota, imleç kaybı, yetki iptali, değişen takip ve Docker kimliğini sınayın. Onayı kaybolan kısmi ve son paketlerde 502 kaydı hem arşivde hem alarm sayacında doğrulayın. Üç günlük kesinti testi, 72 saatlik aralığı beklemeden işler.
2. `LOGSCOPE_PILOT=1 go test -count=1 -v -run '^TestQueuePilot$' ./internal/api` için yerel Docker görüntüsü ve systemd kullanıcı oturumu gerekir. Test geçici bir servis ve konteyner başlatır. Eşitleme uç noktası `503` dönerken iki kez log üretir ve ajanı yeniden açar. Kaynakları durdurur, konteyneri kaldırır ve bağlantıyı açar. Dört kayıt birer kez arşivlenmeli ve kuyruk boşalmalıdır.
3. `cd web && npm test -- queue.spec.ts` ile bekleyen, dolu, boş, çevrimdışı ve kuyruk desteği olmayan ajanları kontrol edin. Derlenmiş güncel merkez gerekir.
4. Saha denemesinde yalnızca ayrılmış test makinesinde hedef kesinti süresini ve en yoğun log akışını birlikte deneyin. Kaynakta üretilen, diske alınan ve merkeze ulaşan kimlikleri karşılaştırın. Kuyruk kotasına ek SQLite alanını, kaynakların rotasyon süresini ve yeniden bağlantıda kuyruğun boşalma hızını ölçün.

## Faz 20 — Kubernetes

Bu pilot gerçek merkezi veya bildirim kanallarını kullanmaz. Test bağımsız SQLite veritabanı, HTTP sunucusu, şifreli ajan kuyruğu ve bellekte çalışan test alıcısı başlatır. Küme kullanıcı bilgileri yalnız yerel okuma yapılandırmasında kalır.

1. İzinli test kümesinde bağlamı, düğüm durumunu, mevcut namespace ve Pod sayılarını kaydedin. Yeni ve benzersiz boş bir namespace oluşturun. [Okuma rolünü](kubernetes-rbac.yaml) yalnızca bu namespace içinde oluşturun. Ajan kimliğiyle komşu namespace’leri ve Secret’ları okuyamadığınızı doğrulayın. [Küme yapılandırmasında](KUBERNETES.md) yalnızca test namespace’ini belirtin.
2. `face-engine-probe` adlı, iki replikalı bir Deployment hazırlayın. Konteyner adı `engine` olmalı. Komut yalnız sizin ürettiğiniz benzersiz deneme satırlarını standart çıktıya yazmalı. Örneğin yazılabilir geçici bir birimdeki işaret dosyasını bir kez okuyup kaldırabilir. Hazırlık kontrolünü ayrı bir işaret dosyasıyla geçici olarak başarısız yapın. Kaynak sınırları kullanın. Yeni namespace dışında Pod silmeyin ve iş yükü değiştirmeyin.
3. Depo kökünde aşağıdaki komutu çalıştırın. Tam yolları kullanın. İkinci terminalde yalnız pilot namespace’inde çalışan operatör olarak ilerleyin. Test her aşama için iki dakika bekler. İzin verilmiş okuma hesabının kendisi ölçekleme veya hata üretme yetkisi taşımaz.

```bash
export LOGSCOPE_KUBE_PILOT_CONFIG=/absolute/path/to/pilot.json
export LOGSCOPE_KUBE_PILOT_DIR="$(mktemp -d)"
printf '%s\n' "$LOGSCOPE_KUBE_PILOT_DIR"
go test ./internal/api -run '^TestKubernetesPilot$' -v -count=1 -timeout=12m
```

4. Test dizininde `initial.ready` oluşunca her replikaya bir farklı satır yazdırın. Satır boşluk içermesin. `kubectl logs` çıktısından doğruladığınız iki değeri satır satır geçici bir dosyaya yazın. Dosyayı atomik olarak `initial.done` adına taşıyın. `scaled.ready` aşamasında üç replikaya çıkın ve üç yeni değerle `scaled.done` hazırlayın. Bu aşamada test merkeze erişilememesini de sınar.
5. `replaced.ready` aşamasında yalnız bu test Deployment’ının tek bir Pod’unu yenileyin. Üç replika hazır olduğunda üç yeni satırla `replaced.done` oluşturun. Toplam 8 satır ve 4 farklı Pod UID’si beklenir.
6. `fault.ready` geldiğinde yalnız test replikalarından birinin hazırlık kontrolünü başarısız yapın. Hazır sayısı 2/3 olduğunda boş `fault.done` oluşturun. `recover.ready` dosyasını gördükten sonra kontrolü düzeltin ve durum 3/3 olduğunda `recover.done` oluşturun. Bir açılış, bir iyileşme, arşivde en az bir Kubernetes olayı ve aynı kaynakta korunmuş eşikler beklenir.
7. Başarısız denemede de pilot namespace’inin oluşturduğunuz UID ile aynı olduğunu doğrulayın ve yalnız bu namespace’i temizleyin. Geçici token’ı kaldırın, mevcut Pod’ları ve Logscope ajanını yeniden kontrol edin. Düğüm kaybı ve bellek tükenmesi için gerçek kesinti üretmek yerine `go test ./internal/collector ./internal/api -run '^TestKubernetes'` çalıştırın.

`192.168.1.104` pilotunda kısa ömürlü hesapla 8/8 kayıt, 12 Kubernetes olayı, bir açılış ve bir düzelme alındı. Pilot sonrası düğüm hazırdı. Başlangıçtaki 24 çalışan, 2 tamamlanmış Pod ve mevcut Logscope ajanı korundu. Kümenin Metrics API’si yoktu. Düğüm ve GPU ölçüm yanıtları için benzetim kullanıldı.
