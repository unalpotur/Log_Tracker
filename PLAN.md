# Logscope geliştirme planı

**Hedef** — Operatör, bir Linux makinesini seçer, servis veya Docker konteyneri için takibi açar ve yeni kayıtları merkezi sunucuda arar. Hata geldiğinde hangi makinede, hangi kaynakta ve ne sıklıkta oluştuğunu görür.

İlk sürüm yalnızca Linux ajanlarını kapsar. Takip açıldığı andan sonraki tüm seviyeler merkeze yazılır. Alarm kuralları depolanan kayıtların kapsamını daraltmaz. Takibi bırakmak kaynak sürecine veya arşive dokunmaz. Genel amaçlı uzaktan komut yürütme kapsam dışıdır.

## Durum

| Faz | Durum | Sonraki kontrol |
|---|---|---|
| 1. Merkezi API | Uygulandı | Gerçek ağda TLS ve yedekten dönüş |
| 2. Linux ajanı | Uygulandı, Debian 12 ve Docker ile denendi | Diğer dağıtımlar ve arm64 donanım |
| 2.1. Panelden SSH kurulumu | Uygulandı, tarayıcıdan Debian sanal makinesinde doğrulandı | Hedef ağın SSH ve sudo kuralları |
| 3. Takip ve arşiv | Uygulandı | Ağ kesintisi ve log rotasyonu |
| 4. Alarm ve panel | Uygulandı, tarayıcı testleri geçti | Gerçek servis verisiyle yanlış alarm oranı |
| 5. Pilot | Yerel kontroller geçti, saha testi bekliyor | Ayrı makinelerde kabul ve kapasite ölçümü |
| 6. Genişletme | Planlandı | Pilot ölçümlerine göre önceliklendirme |

## Faz 1 — Merkezi API ve veri katmanı

- Go ile HTTP API, yerleşik web paneli ve tek sunucuya ait kalıcı SQLite veritabanı.
- Yönetici oturumu, ajan başına ayrı anahtar, anahtar yenileme ve uzak bağlantılar için TLS.
- Ajan, kaynak, takip başlangıcı, okuma konumu, log ve alarm tabloları.

**Kabul ölçütü** — Yetkisiz istek reddedilir. Bir ajan diğerine ait kaynağa yazamaz. Sunucu yeniden başladıktan sonra takip tercihleri ve geçmiş korunur.

## Faz 2 — Linux ajanı ve kaynak keşfi

- Linux amd64 ve arm64 için systemd birimi ve konsolda tanılama. Ajan bağlantıyı kendisi başlatır.
- Makine adı, IP, son bağlantı ve Linux servislerinin durumları. Yerel Docker varsa konteyner adı, kimliği, görüntüsü ve durumu.
- journald okuma hataları ve Docker erişim sorunlarının ayrı raporlanması.

**Kabul ölçütü** — Docker olmayan makinede servisler görülebilir. Durdurulmuş servisler listelenir. Ajan kapandığında panelde çevrimdışı görünür. Kurulum ve yeniden başlatma gerçek Linux üzerinde doğrulanır.

## Faz 2.1 — Panelden Linux ajanı kurma

- **Ajan kur** ekranında tek IP, SSH portu, kullanıcı adı, parola ve isteğe bağlı Docker izni.
- Yalnızca HTTPS yönetici oturumunda SSH kimliği kontrolü. Kullanıcı onayından sonra sunucu anahtarını karşılaştırma. Parolanın kayıt ve günlüklere yazılmaması.
- Hedef mimariyi seçme, gömülü ikiliyi aktarma, merkeze HTTPS erişimini sınama, bağımsız ajan hesabı ve systemd servisi oluşturma.
- Kurulum sonucunu ilk envanterle doğrulama. Servis listesi gecikiyorsa bekleme durumunu gösterme. Mevcut ajanın üzerine yazmayı önleme.

**Kabul ölçütü** — Parola ilk kimlik sorgusunda gönderilmez. Sunucu anahtarı değişince SSH kimlik doğrulaması başlamaz. Kurulumdan sonra servisler otomatik listelenir. Docker izni açılan makinede konteyner de görünür. İlk seçim öncesinde log aktarımı yoktur. Ajan yeniden başlayınca takip edilen iki kaynaktan da yeni hatalar alınır.

## Faz 3 — Seçimli takip ve merkezi arşiv

- Takibi başlatma ve bırakma. Birim bazında journald kayıtları, Docker standart çıktı ve hata akışları.
- Başarılı yazım sonrasında ilerleyen zaman penceresi, tekrar gönderim koruması ve bağlantı kesintisinden sonra kaldığı yerden okuma.
- Tüm seviyeler için saklama, arama, kaynak ve zaman filtresi, daha eski kayıtlara erişim.

**Kabul ölçütü** — Seçili olmayan kaynaktan kayıt alınmaz. Aynı paketi iki kez göndermek kayıt sayısını artırmaz. Takip kapatılıp açıldığında aradaki zaman içeri alınmaz. Kaynakta hâlâ bulunan kayıtlar bağlantı geri geldiğinde aktarılır.

## Faz 4 — Alarm motoru ve operatör paneli

- Hata ve kritik seviyelerin otomatik tespiti. Kaynak bazlı ek metin kuralı.
- Aynı kaynaktaki aynı hatanın tekrarlarını gruplama, ilk ve son görülme zamanı, çözüldü işlemi ve yeni olayda yeniden alarm.
- Ajan listesi, kaynak seçimi, canlı kayıtlar, zaman grafiği, alarm ayrıntısı ve filtrelenmiş arşive geçiş.

**Kabul ölçütü** — İki bilgi kaydı ve aynı hatanın iki tekrarı dört log, iki tekrarlı bir açık alarm oluşturur. Çözümden sonra yeni hata yeni alarm açar. Panel kapalıyken de toplama ve alarm üretimi sürer.

## Faz 5 — Linux pilotu ve yayına hazırlık

1. Güvenilir TLS sertifikasıyla merkez kurulur. systemd kullanan ayrı bir Linux makinesine ajan kurulur.
2. [Pilot senaryoları](docs/PILOT.md) Docker olan ve olmayan makinelerde çalıştırılır. Sayılar, gecikme, kesinti süresi ve kullanılan sürümler kaydedilir.
3. En yoğun iş yükünde saniyedeki kayıt sayısı, günlük disk büyümesi, kuyruk gecikmesi ve arama süresi ölçülür. Yedekten dönüş denenir.
4. Gerçek loglardaki kişisel veriler ve sırlar için maskeleme, erişim politikası, disk alarmı ve saklama süresi kurumla kararlaştırılır. Onaylı bir politika olmadan otomatik silme açılmaz.

**Yayın kapısı** — Kaynak ile merkezi sayımlar açıklanabilir biçimde uyuşur. Yetki ve yedekten dönüş testleri geçer. Veri kaybı riski olan rotasyon ve kapasite sınırları belgelenir. Çapraz derleme bu faz için yeterli değildir.

## Faz 6 — Ölçek ve entegrasyonlar

Öncelik pilot ölçümleriyle belirlenecek.

- Yerel kalıcı kuyruk, journald okuma imleçleri, hızlı log rotasyonuna dayanıklılık ve uzun kesinti testleri.
- Dosyaya yazan uygulamalar, özel günlük dizinleri ve yeniden oluşturulan konteynerler için açık kimlik politikası.
- Eşik ve zaman pencereli kurallar, çevrimdışı ajan alarmı, bakım zamanları, susturma, e-posta ve Telegram bildirimleri.
- Rol tabanlı yetki, denetim izi ve imzalı ajan güncellemeleri.
- Hacim gerektirirse PostgreSQL veya Loki için karşılaştırmalı yük testi, veri aktarımı ve geri dönüş provası.

**Kabul ölçütü** — Her entegrasyon ayrı bir pilotta denenir. Depo değişirse geçmiş arama sonuçları ve alarm ilişkileri örnekleme ve sayımla doğrulanır. Diğer işletim sistemleri ayrı bir kapsam kararı gerektirir.
