# Logscope geliştirme planı

**Hedef** — Operatör, bir Linux makinesini seçer, servis, Docker konteyneri veya Kubernetes kaynağı için takibi açar ve yeni kayıtları merkezi sunucuda arar. Hata geldiğinde hangi makinede, hangi kaynakta ve ne sıklıkta oluştuğunu görür.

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
| 6. Genişletme | Entegrasyonlar uygulandı | Depo değişikliği ölçülen hacme bağlı |
| 7. Akıllı alarm ve bildirim | Uygulandı | Kurumun seçtiği gerçek alıcılarla teslim kontrolü |
| 8. Ajan ve servis sağlığı | Uygulandı | Gerçek ağda kesinti ve iyileşme bildirimleri |
| 9. Gelişmiş kurallar | Uygulandı | Gerçek log örnekleriyle istisnaları ve yanlış alarm oranını değerlendirme |
| 10. Canlı log ekranı | Uygulandı | Yoğun kaynaklarda ve ters vekil arkasında akış gecikmesini ölçme |
| 10.1. Kalıcı Docker takibi | Uygulandı, gerçek Compose yeniden oluşturma testi geçti | Diğer makinelerde ajan sürümünü ve Compose etiketlerini doğrulama |
| 11. Sistem ölçümleri | Uygulandı, Linux amd64 ve NVIDIA GPU ile denendi | Diğer makinelerde ajan yükseltme ve arm64 donanım denemesi |
| 12. Veri koruma | Uygulandı, ayrı test arşivinde doğrulandı | Kuruma uygun saklama süresini ve maskelenecek alanları belirleme |
| 12.1. Ajan izinleri ve anahtar yenileme | Faz 13 yönetim ekranına eklendi | Hedef makinelerin aygıt ve sürücü ayarlarını doğrulama |
| 12.2. Akıllı GPU sağlık yönetimi | Uygulandı, amd64 üzerinde NVML ve alarm döngüsü doğrulandı | Planlı sürücü güncellemesi sonrası kontrol ve fiziksel arm64 testi |
| 13. Ajan yönetimi | Uygulandı, Ubuntu 22.04 amd64 sanal makinesinde doğrulandı | Diğer dağıtımlarda ve arm64 donanımda bakım denemesi |
| 14. Hata analizi | Uygulandı, Linux amd64 üzerinde yerel modelle doğrulandı | Farklı servislerden etiketli olaylarla önerilerin doğruluğunu değerlendirme |
| 14.1. GPU hızlandırma ve model seçimi | Uygulandı, RTX 3050 üzerinde CUDA ve CPU geçişleri denendi | Farklı NVIDIA kartları, bellek yükleri ve büyük modellerde gecikme ölçümü |
| 15. Erişim yönetimi | Uygulandı, API ve tarayıcıda müşteri ayrımı doğrulandı | Kurumun kullanıcılarını, grup atamalarını ve bildirim alıcılarını doğrulama |
| 16. Denetim günlüğü | Uygulandı, yetkiler ve işlem geçmişi API ve tarayıcıda doğrulandı | Kurumun denetim kayıtları için saklama ve yedekleme süresini belirleme |
| 17. Planlı bakım | Uygulandı, yeniden başlatma ve bir dakikalık otomatik bitiş yerel test alıcısıyla doğrulandı | Onaylı bir alıcıyla gerçek bakım takvimini deneme |
| 18. Bildirim yönlendirme | Uygulandı, systemd ve Docker pilotunda yerel alıcıyla ve tarayıcıda doğrulandı | Gerçek kanal alıcıları ile müşteri gruplarının eşleşmesini yöneticiyle doğrulama |
| 19. Kalıcı ajan kuyruğu | Uygulandı, iki yeniden başlatma ve konteyner kaldırma yerel pilotta doğrulandı | Gerçek ağda uzun kesinti, disk doluluğu ve hızlı rotasyon ölçümleri |
| 20. Kubernetes takibi | Uygulandı, `192.168.1.104` pilotunda ölçekleme, Pod değişimi, kuyruk ve alarm döngüsü doğrulandı | Metrics API ve GPU adaptörü bulunan bir kümede gerçek ölçümler |
| 20.1. Panelden Kubernetes erişimi | Uygulandı. Pilot makinede erişim açma, yetki sınırı ve belirteç yenileme doğrulandı | Yerel kubeadm ve ajan başına tek namespace. Diğer kurulumlar için elle yapılandırma |
| 20.2. Kubernetes kaynak görünümü | Uygulandı. Namespace grupları, Pod ve konteyner ağacı, son uygulama logu ve üst kaynak bağlantıları doğrulandı | Mevcut seçimler korunur |
| 21. Merkez ve veri koruma | Uygulandı | Eski merkezlerde maskeleme tercihlerini inceleme |
| 22. Log toplama ve disk sağlığı | Uygulandı | Uzun satır, kuyruk, saat farkı, disk alarmı ve temizlik |
| 23. Alarm kalitesi | Uygulandı | Gruplama, seviye ve Türkçe eşleşme |
| 24. Panel ve sorgular | Uygulandı | Filtreler, yavaş sorgular, erişilebilirlik ve önbellek |
| 25. Bildirim teslimi | Uygulandı | Müşteri hedefleri, Telegram, webhook ve dış sağlık kontrolü |
| 26. Oturum ve sunucu güvenliği | Uygulandı | Sistem servisini hedef dağıtımda doğrula |
| 27. Veri ömrü ve bakım | Uygulandı | Hedef sistemde yedekleme zamanlayıcısını ve SSH yetkilerini doğrula |
| 28. Kalite denetimleri | Uygulandı | Hedef ortam pilotlarını izle |
| 29. Giriş güvenliği, kurtarma ve maskeleme | Uygulandı | Giriş sınırlarını ve kurumun log biçimlerini pilotta izle |
| 30. Merkez diski ve yedekler | Uygulandı | Yedek rotasyonu, geri yükleme ve disk alarmı |
| 31. Toplu ajan güncelleme | Uygulandı | Sürüm karşılaştırması ve aşamalı dağıtım |
| 32. Dosya takibi | Uygulandı | Dosya rotasyonu ve kalıcı okuma konumu |
| 33. Kubernetes ölçümleri | Uygulandı | Pod ve konteyner bazında CPU, bellek ve GPU |
| 34. Arşiv performansı | Uygulandı | Büyük veriyle sorgu ve temizlik ölçümleri |
| 35. İlişkili alarmlar ve analiz | Uygulandı | Müşteri kapsamlı eşleşme nedenleri ve isteğe bağlı model analizi |
| 36. Hata izleri, bildirimler ve kurtarma | Uygulandı | Hata cümleleri, Python ve Go izleri, dış izleyici, Telegram özeti ve kayıp merkez anahtarı |
| 37. Büyük arşivlerin silinmesi | Uygulandı | Kesintiden devam, bağımsız yazımlar ve açık alarm dizini |
| 38. İmzalı Linux ajanları | Uygulandı | [Anahtar dağıtımı](docs/KURULUM.md#imzalı-ajan-güncellemesi), geçerli ve hatalı imza, imzasız yükseltme uyumluluğu |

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

Kubernetes ve dosya kaynakları aynı ajanla izlenebilir.

- Yerel kalıcı kuyruk ve journald imleçleri Faz 19 kapsamında uygulandı. Saha pilotunda rotasyon ve uzun kesinti sınırları ölçülecek.
- Birden fazla Kubernetes kümesinde iş yükü, Pod ve konteyner takibi Faz 20 kapsamında uygulandı.
- İzin verilen günlük dizinlerinde dosya takibi Faz 32 kapsamında uygulandı. Yeniden oluşturulan konteynerlerin kimlik politikası Faz 10.1 kapsamında uygulandı.
- Bildirim kanalları ve kaynak sessize alma Faz 7, planlı bakım Faz 17, kanal bazında yönlendirme Faz 18 kapsamında uygulandı.
- İsteğe bağlı imzalı ajan güncellemeleri Faz 38 kapsamında uygulandı. Rol tabanlı yetki Faz 15, denetim izi Faz 16 kapsamında uygulandı.
- Hacim gerektirirse PostgreSQL veya Loki için karşılaştırmalı yük testi, veri aktarımı ve geri dönüş provası.

**Kabul ölçütü** — Her entegrasyon ayrı bir pilotta denenir. Depo değişirse geçmiş arama sonuçları ve alarm ilişkileri örnekleme ve sayımla doğrulanır. Diğer işletim sistemleri ayrı bir kapsam kararı gerektirir.

## Faz 7 — Akıllı alarm ve bildirim

- Yeni kayıtlar için kaynak bazlı kayan zaman penceresi ve hata eşiği. Kritik kayıtlar ile mevcut ek metin kuralları korunur.
- Tekrarlar için bekleme süresi, sessize alma, yeni eşleşme yoksa güncel okuma konumuna dayalı kapanış.
- Telegram, e-posta ve HTTPS webhook bağlantısı. Kanal bazında deneme, son gönderimler ve başarısız teslim takibi.
- Kanal bilgilerini şifreleme, loglarla aynı işlemde kalıcı bildirim kuyruğu, sınırlı yeniden deneme ve yeniden başlatma sonrası devam.

**Kabul ölçütü** — Parçalı ve yinelenen veriler eşik sayımını bozmaz. Kapanış açılıştan önce gönderilmez. Kuyruk merkez yeniden başladığında korunur. Demo dışarıya gönderemez. Gerçek alıcılar kullanıcı tarafından bağlanır.

## Faz 8 — Ajan ve servis sağlığı

- Merkez, daha önce bağlanmış her ajanı panelden bağımsız denetler. 60 saniye veri gelmezse tek bağlantı alarmı açar. Geçerli bir envanter veya log paketi bağlantıyı doğrular.
- Takipteki systemd servisleri ve Docker konteynerleri için iki ardışık olumsuz envanterden sonra kaynak başına bir alarm açılır. Aynı kaynağın çalıştığı doğrulandığında alarm otomatik kapanır.
- Operatör sistem sağlığı alarmlarını süzer, süreyi ve kapanış nedenini görür. Kaynak özelinde sağlık denetimini kapatabilir veya dış bildirimleri sessize alabilir.
- Kesinti ve iyileşme bildirimleri Faz 7 kuyruğunu kullanır. Bir ajan kesintisi o makinedeki tüm servislerin durduğu anlamına gelmez. Sağlık olayları arşive yapay log eklemez.

**Kabul ölçütü** — İlk bağlantıyı bekleyen ajan, anlık duraklama ve eksik tarama yanlış alarm üretmez. Süregelen kesinti yeniden başlatma sonrasında ikinci bir alarm açmaz. Takipten çıkmak iyileşme bildirimi göndermez. Gerçek systemd ve Docker denemesinde iki kaynak için ayrı açılış ve iyileşme kaydedilir. Eski loglar, takipler, alarm kimlikleri ve gönderim sırası korunur.

## Faz 9 — Gelişmiş kurallar

- Her servis ve konteyner için metin, düzenli ifade ve seviye koşulları. Koşulları ve grupları ayrı ayrı **VE** veya **VEYA** ile birleştirme.
- Varsayılan hata takibine ek eşleşme tanımlama veya değerlendirmeyi eşleşen kayıtlarla sınırlama. Metin veya regex ile istisna tanımlama. Kritik kayıtlar ve kaynak sağlığı denetimleri her iki modda da korunur.
- Kaydetmeden önce örnek bir logla kuralı sınama. Hatalı koşulu gösterme ve kayıt sırasında alarm dışında kalan logların nedenini arşivde saklama.

**Kabul ölçütü** — Aynı kayıt birkaç gruba uysa da bir kez sayılır. İstisnalar arşivde kalır, eşiği ve gönderim kuyruğunu etkilemez. Kural denemesi veri yazmaz. Geçersiz regex mevcut ayarları değiştirmez. Önceki sürümün takipleri, metin kuralları ve açık alarmları korunur. Geçici systemd servisi ve Docker konteynerinde eşleşme ve istisna ayrı ayrı doğrulanır.

## Faz 10 — Canlı log ekranı

- Merkezde kaydedilen logları Server-Sent Events (SSE) ile açık ekrana gönderme. Ajan, kaynak, seviye ve mesaj filtrelerini arşivle paylaşma.
- En yeni 100 eşleşmeyi ekranda tutma. Yukarı kaydırınca veya operatör duraklatınca görüntüyü sabitleme, gelen kayıtları sayma ve devam edildiğinde en sona dönme.
- Bağlantı geri geldiğinde son kayıt kimliğinden devam etme. Arka plandaki sekmenin bağlantısını bırakma ve oturumu biten kullanıcıya veri göndermeyi durdurma.

**Kabul ölçütü** — Gerçek systemd ve Docker kayıtlarının kimlikleri arşivle eşleşir. Başarısız veya tekrarlanan paketten fazladan satır gelmez. Kesinti sırasında 100'den fazla kayıt biriktiğinde tüm ara sayfalar sırayla okunur. Duraklatma alarm üretimini etkilemez. Uzun mesajın tamamı ayrıntı penceresinden kopyalanabilir.

## Faz 10.1 — Kalıcı Docker takibi

- Mevcut Docker kimliği kaybolduğunda aynı ajanda Compose projesi ve servisiyle eşleştirme. Bu bilgiler bilinmiyorsa tam konteyner adına göre eşleştirme. Panelden sabit kimlikle takip seçeneği.
- Kaynak numarasını, logları, okuma konumunu, alarm ayarlarını ve bildirimleri koruma. Eski ve yeni konteyner kimliklerini, zamanı ve eşleşme yöntemini geçmişte gösterme.
- Eksik envanterde, çakışan takiplerde, birden fazla adayda ve başka bir kaynağın geçmişi veya ayarları varsa otomatik geçişi engelleme.

**Kabul ölçütü** — Gerçek Compose yeniden oluşturma işleminde iki farklı konteynerin logları tek takipte görünür. Eski kimlikle gelen yeni sürüm paketleri reddedilir. Aynı adlı farklı ajanlar ayrıdır. Sabit kimlikle takipte yeni konteyner devralınmaz. Çalışan yeni konteynerin kesin eşleşmesi önceki kesinti alarmını kapatır.

## Faz 11 — Sistem ölçümleri

- Ajan başına CPU, RAM, yerel disk doluluğu ve kullanılabilir alan. NVIDIA kartları için kullanım yüzdesi, sıcaklık ve GPU belleği. Docker erişiminden bağımsız, isteğe bağlı GPU izni.
- Log aktarımından ayrı ölçüm gönderimi, merkez zamanına göre dakika başına son örnek ve 24 saatlik geçmiş. Ölçüm paketi ajan bağlantısı alarmını kapatmaz.
- Ajan karşılaştırması, makine ayrıntısında disk ve kart seçimi, 1/6/24 saatlik grafik, klavyeyle gezinme ve ölçüm tablosu. Eski veya eksik veri açıkça işaretlenir.

**Kabul ölçütü** — Ajanlar birbirinin ölçümüne yazamaz. Yeniden başlatmada geçmiş korunur. GPU izni verilmediğinde CPU, RAM ve disk okunur. Kullanımın sıfır olması, ölçüm yokluğu ve ayrılmış GPU belleği ayırt edilir. Eski ajanlar log takibini sürdürebilir. Ölçüm geçmişinin sınırı log arşivini değiştirmez.

## Faz 12 — Veri koruma

- **Log arşivi → Veri koruma** ekranında tüm ajanların log sayısı, en eski kayıt, son temizlik ve etkin maskeleme durumu.
- Oluşma zamanına göre 1–3650 gün saklama. Varsayılan süresiz saklama. Elle temizleme ve otomatik temizliği açma için ayrı önizleme ve onay. Her işlemde en fazla 2.000 log ve 16 MiB mesaj.
- Merkezde yeni logların parola, erişim anahtarı, e-posta adresi ve belirlenen alanlarını kayıttan önce maskeleme. Kayıt oluşturmadan örnek mesajla deneme. Mevcut ajanlı kurulumlarda otomatik bir içerik değişikliği yapılmaz.

**Kabul ölçütü** — Onaysız, başka oturuma ait, tekrarlanan ve süresi geçmiş silme istekleri reddedilir. Yarım kalan paketler, kayan alarm penceresi, kaynak kimlikleri ve bildirim kuyruğu korunur. Arşiv tamamen boşalsa bile sonraki logun kimliği ilerler. Alarm kuralları özgün içerikle çalışırken arşiv, canlı akış ve yeni alarm metinlerinde yalnızca maskelenmiş sonuç görünür. Ayarlar yeniden başlatmadan sonra korunur. Demo yalnızca önizlemeye izin verir.

## Faz 13 — Ajan yönetimi

- **Ajanlar → makine → Ajanı yönet** ekranında sürüm karşılaştırması ve son on bakım işlemi. Eski ajanlar sürüm göndermeden çalışmaya devam eder.
- HTTPS yönetici oturumu, doğrulanmış SSH sunucu anahtarı ve makinedeki merkez adresi ile ajan anahtarının eşleşmesi. Güncellemede çalışan dosyanın değişimi, onarımda standart systemd birimi ve varsa merkez CA sertifikasının yeniden kurulması.
- Adı yazarak kaldırma, anahtar iptali, takibi durdurma ve geçmişi koruma. Ulaşılamayan ajanlar için uzak makineye dokunmadan yalnızca merkezden çıkarma.

**Kabul ölçütü** — Hatalı hedef veya kimlikte dosyalara dokunulmaz. Servis başlatılamadığında önceki dosyalar geri yüklenir. Güncelleme ve onarımın doğrulanması için beklenen dosya özetiyle yeni bir süreçten servis envanteri gerekir. Kaynak kimliği, seçim, okuma konumu ve geçmiş korunur. Kaldırılan ajan veri gönderemez, yeni sağlık alarmı açmaz ve aynı adla tekrar kurulabilir. SSH parolası işlem geçmişine yazılmaz.

## Faz 12.1 — Ajan izinleri ve anahtar yenileme

- Faz 13'te eklenen **Ajanı yönet** ekranından NVIDIA ve Docker erişimini ayrı ayrı açma ve kapatma. Ajan hesabı ve mevcut anahtar doğrulanır. Docker grubuna erişim için makine adıyla ek onay gerekir.
- GPU aygıtının görünmediği, izinlerin yetersiz olduğu veya NVIDIA sürücüsü ile NVML kütüphanesinin uyuşmadığı durumları ayrı gösterme.
- SSH üzerinden ajan anahtarını değiştirme. Yeni anahtarla gelen ilk geçerli servis envanteri ve anahtar geçişi aynı işlemde kaydedilir.

**Kabul ölçütü** — İzin değişimi ajan sürümünü değiştirmez. Docker takibi kapalıyken yanlış kesinti alarmı oluşmaz. Erişim geri geldiğinde aynı kaynak ve okuma konumuyla devam edilir. Hatalı envanter veya yerel geri dönüş eski anahtarı iptal etmez. SSH üzerinden oluşturulan yeni anahtar API yanıtlarında, işlem geçmişinde ve panelde görünmez.

## Faz 12.2 — Akıllı GPU sağlık yönetimi

- NVIDIA GPU kullanımını, sıcaklığını ve belleğini doğrudan NVML ile oku. Kütüphane kullanılamıyorsa `nvidia-smi` ile dene. GPU sorgusu log takibini bekletmesin.
- Çalışan sürücüyü, varsa diskteki çekirdek modülünü ve sistem NVML sürümünü karşılaştır. Panelde okunan sürümleri, ölçüm yöntemini ve bakım önerisini göster.
- Sürüm uyuşmazlığı için ajan başına tek açık alarm ve eşleşen etkin kanallara bildirim gönder. Geçerli ölçümde sürüm farkı kalmadığında otomatik kapat. Makineyi yeniden başlatma.

**Kabul ölçütü** — Ölçüm sürerken de bakım uyarısı görünür. Aynı uyumsuzluk merkez yeniden açılınca yeni alarm üretmez. Envanter, zaman aşımı veya başka ajanın ölçümü GPU alarmını kapatmaz. GPU ölçümü çevrimdışı ajan alarmını kapatmaz. NVIDIA erişimi kapatılırsa yanlış iyileşme iletilmez. Mevcut kayıtların kimlikleri ve bildirim sırası korunur.

## Faz 14 — Hata analizi

- **Analiz et** ile log, log alarmı ve sağlık alarmı için olası nedeni ve izlenecek adımları Türkçe göster. İstek iptal edilebilsin ve işlem tekrar çalıştırılabilsin.
- Aynı kaynağın yakın kayıtlarını sınırla ve maskele. Yerel modele yalnızca gerekli olay alanlarını gönder. Gösterilen adımları incelenen kayıtlara uyan hazır kontrol listelerinden seç.
- Modeli isteğe bağlı olarak merkezde çalıştır. Demo, modelin kapalı olması, yoğunluk ve geçersiz yanıt gibi durumlarda kural tabanlı sonucu gerekçesiyle göster.

**Kabul ölçütü** — Gerçek arşivi yalnızca yönetici ve ilgili gruptaki operatör analiz edebilir. İstemci başka bir metin, model veya hedef gönderemez. Farklı kaynaklardan satırlar karışmaz. Analiz sürerken log alımı devam eder. Analiz alarmı kapatmaz, bildirim göndermez ve makinede komut çalıştırmaz. Model çıktısı ve kural tabanlı değerlendirme arayüzde ayırt edilebilir.

## Faz 14.1 — GPU hızlandırma ve model seçimi

- **Alarmlar → Analiz ayarları** ekranından merkezde kurulu GGUF modellerinden birini ve Otomatik, GPU veya CPU modunu seç. Kaydedilen ayarları yeniden başlatma sonrasında koru.
- Uygun NVIDIA kartında CUDA kullan. GPU belleği yetersizse, kart yoksa veya CUDA başlatılamazsa CPU'ya geç. Her iki yol da kullanılamadığında kural tabanlı sonuç ver.
- Gerçek işlemciyi, model sürecinin RAM ve GPU belleğini, karttaki boş alanı, son analiz süresini ve geçiş nedenini göster. Deneme için arşivden bağımsız sabit örnek kullan.

**Kabul ölçütü** — Aynı anda tek model çalışır. Modelin GPU kullandığı kendi süreç kimliğiyle doğrulanır. Etkin bir analiz sırasında seçim değiştirilemez. Başka bir oturumun güncel seçimi eski bir istekle ezilemez. İstemci dosya yolu, komut veya model indirme adresi veremez. Doksan saniye kullanılmayan model bellekten çıkarılır. Model seçimi ajanlara ve takip edilen uygulamalara müdahale etmez.

## Faz 15 — Erişim yönetimi

- Mevcut `admin` girişi korunur. Yöneticiler kişisel hesapları ve müşteri gruplarını panelden yönetir. İzleyiciler okur, operatörler takip, kural, analiz ve alarm işlemlerini kendi gruplarında yürütür.
- Bir ajan en çok bir gruba, bir kullanıcı birden fazla gruba atanabilir. Grupsuz ajanları yalnızca yöneticiler görür. Merkezin bildirim kanalları ve veri saklama ayarları ortaktır.
- Üyelik, rol, parola ve hesap durumu değişince etkilenen oturumlar ve canlı akışlar sona erer. Eski bir düzenleme formu güncel grup atamasını ezemez.

**Kabul ölçütü** — Arşiv, akış, grafik, alarm, ölçüm ve tekil kayıt sorgularında aynı müşteri sınırı uygulanır. Yetkisiz istekler takip ayarını, alarmı veya merkez yapılandırmasını değiştiremez. Kurulum yöneticisi kalır, yeniden başlatma sonrasında kullanıcılar ve atamalar korunur. Demo kişisel parola kabul etmez.

## Faz 16 — Denetim günlüğü

- **Erişim yönetimi → Denetim günlüğü** üzerinden yöneticilere oturum, kullanıcı, grup, ajan, takip, alarm çözümü ve merkez ayarı işlemlerini göster. Kullanıcı, hedef, bağlantı IP’si, işlem türü, sonuç ve tarih aralığına göre arama sağla.
- İşlemi yapan hesabın o anki rolünü, hedefi ve sonucu merkezde koru. Başarısız girişte doğrulanmamış kullanıcı adını saklama. Parolaları, anahtarları, kanal adreslerini, kural ve log metinlerini günlük dışında tut.
- Kurulum ve bakım boyunca aynı kaydın sonucunu güncelle. Doğrulanamayan işlemi ve merkez yeniden başladığında yarıda kalan işi ayrı göster.

**Kabul ölçütü** — İzleyici, operatör ve demo günlük verisi okuyamaz. SQLite değişikliği ve denetim kaydı birlikte tamamlanır. Hesap silme, log temizliği veya yeniden başlatma geçmişi silmez. Sayfalama sırasında yeni kayıt gelirse eski sayfalarda satır tekrarlanmaz.

## Faz 17 — Planlı bakım

- **Bildirimler → Planlı bakım** üzerinden yöneticiye tüm ajan veya takip edilen tek bir systemd servisi ya da Docker konteyneri için süreli bildirim erteleme olanağı ver. Hemen başlatma, ileri tarih, iptal, erken bitirme ve geçmişi destekle.
- Bakım sürerken takip, ölçüm ve alarm değerlendirmesini sürdür. Etkilenen ajan, kaynak, açık alarm ve bekleyen gönderimlerde bitiş saatini göster.
- Planı ve işlem kaydını birlikte sakla. Bakım notunu yalnızca yöneticilere göster ve denetim günlüğüne ekleme.

**Kabul ölçütü** — Çakışan planlar reddedilir. Aynı ajanın diğer kaynaklarına ait bildirimler devam eder. Bakım sırasında açılıp kapanan olay mesaj üretmez. Açık kalan yeni olay için kanal başına güncel tekrar sayısıyla tek açılış sıraya girer. Önceden bildirilmiş olayın kapanışı kaybolmaz. Merkez yeniden başlasa da plan korunur. Bakımın bitmesi kalıcı sessize alma ayarını değiştirmez.

## Faz 18 — Bildirim yönlendirme

- **Bildirimler** ekranında Telegram, e-posta ve webhook için ayrı kurallar tanımla. Tüm makineleri, bir müşteri grubunu, bir ajanı veya takip edilen tek bir kaynağı alarm türleriyle eşleştir.
- **Yönlendirmeyi dene** ile kayıtlı kuralları mesaj göndermeden değerlendir. Bağlantı ayarını, sessize alma durumunu ve planlı bakımı göster.
- Geçerli ayarı sürüm numarasıyla koru. Kural ve grup değişikliklerinde kapsam dışı kalan bekleyen gönderimleri aynı işlemde iptal et. Yönetici değişikliğini denetim günlüğüne ekle.

**Kabul ölçütü** — Güncelleme öncesindeki kanalların davranışı korunur. Birden çok kurala uyan alarm için kanal başına tek açılış oluşturulur. Sonradan eklenen bir alıcı geçmiş açılış, hatırlatma veya kapanış almaz. Gruptan çıkarılan ajanın eski gruba özel bekleyen bildirimleri gönderilmez. Docker kimliği değiştiğinde aynı takip kaydının kuralı korunur. Önizleme log, alarm veya gönderim oluşturmaz.

## Faz 19 — Kalıcı ajan kuyruğu

- Geçici merkez kesintilerinde son onaylı takiplerle log okumayı sürdür. Şifrelenmiş paketleri disk kotası içinde koru. Kaynak başına yerel okuma konumunu ve merkezin onayladığı konumu ayrı sakla.
- Yeniden başlatmada kuyruğu aç, bağlantı dönünce eski paketleri sırayla gönder. Kaybolan onaylar aynı logu veya alarmı iki kez saydırmasın. Kapatılan takibin verisini yeni takibe aktarma.
- journald imleci geçersizse zaman aralığına dön. Docker kimliğini değiştirmeden önce bekleyen paketleri aktar. Ajan ayrıntısında son kuyruk durumunu ve kota uyarısını göster.

**Kabul ölçütü** — Merkez kapalıyken kaydedilen paketler, ajan yeniden başlasa ve eski konteyner silinse bile bir kez işlenir. Kota dolunca mevcut kayıtlar korunur. Yetkilendirmesi reddedilen ajan eski listeyle okumaya devam etmez. Eski ajanlar merkez güncellemesinden sonra çalışır.

## Faz 20 — Kubernetes takibi

- **Envanter** — Panelde birden fazla Kubernetes kümesini ayrı göster. Küme altında düğümleri (Node) ve namespace'leri listele. Her namespace içinde Deployment, StatefulSet, DaemonSet, Pod ve konteynerleri keşfet. Yalnızca yetki verilen kaynakları salt okunur Kubernetes erişimiyle izle.
- **Kalıcı takip** — Operatör bir iş yükünü, tek bir Pod'u veya belirli bir konteyneri seçebilsin. İş yükü takibinde küme, namespace ve sahiplik zincirindeki kaynak kimliklerini (UID) kullan. Pod yenilendiğinde veya replika sayısı değiştiğinde yeni Pod'ları otomatik izle. Tek Pod seçimini aynı adlı başka bir Pod'a taşıma.
- **Loglar ve olaylar** — Seçili kaynakların loglarını merkezi arşive ve canlı akışa bağla. Her kayıtta küme, namespace, iş yükü, Pod ve konteyner bilgisini koru. Kubernetes olaylarını (Events) ilgili kaynağın zaman çizelgesinde göster. Bağlantı kesintilerinde Faz 19 kuyruğunu kullan.
- **Ölçümler** — Düğüm ve iş yükü düzeyinde erişilebilen CPU, RAM ve GPU kullanımını göster. Ölçüm alınamıyorsa nedenini belirt. Eksik değeri sıfır olarak gösterme.
- **Alarmlar** — `CrashLoopBackOff`, `OOMKilled`, `ImagePullBackOff`, uzun süren `Pending`, sık yeniden başlatma, `NodeNotReady` ve hazır replika sayısının hedefin altında kalmasını izle. Süre ve tekrar eşiklerini ayarlanabilir yap. Düzelme, bakım penceresi ve bildirim yönlendirme kurallarını uygula.
- **Hata analizi** — Kullanıcı **Analiz et** seçtiğinde ilgili maskelenmiş logları, olayları ve kaynak durumunu mevcut yerel LLM analizine dahil et. Müşteri gruplarının erişim sınırlarını arşiv, canlı akış, alarm ve analizde koru.

### Saha pilotu

**Sonuç** — Bir Deployment iki replikadan üçe çıkarıldı ve bir Pod yenilendi. Dört farklı Pod kimliğinden toplam 8 deneme kaydı, kesinti sonrası kuyruk aktarımı dahil, birer kez arşivlendi. Merkeze 12 Kubernetes olayı geldi. Hazırlık kontrolü başarısız olduğunda açılış, düzelince kapanış yerel alıcıda doğrulandı. Test namespace’i silindi. İlgisiz namespace ve Secret erişimleri reddedildi. Kümede Metrics API yoktu. CPU, RAM, GPU, düğüm kesintisi ve OOMKilled senaryoları benzetimli API ile sınandı.

[Kurulum ve kullanım](docs/KUBERNETES.md) · [Pilotu tekrarlama](docs/PILOT.md#faz-20--kubernetes)


1. `192.168.1.104` üzerindeki Kubernetes kümesinde önce salt okunur erişimi, görülebilen namespace'leri ve kullanılabilen ölçümleri doğrula. Mevcut servisleri ve iş yüklerini değiştirme.
2. Ayrı bir test namespace'inde `face-engine` örneğine benzer bir Deployment oluştur. Takibi aç, iki replikadan üçe çık ve bir Pod'u yenile. Her adımda benzersiz deneme kayıtlarını kaynak ve merkez tarafında karşılaştır.
3. Test iş yükünde kontrollü hata ve iyileşme üret. Bildirimleri yerel test alıcısında doğrula. Düğüm kesintisi ve bellek tükenmesi gibi riskli durumları benzetilmiş olaylarla sına. Yalnızca pilot için oluşturulan kaynakları temizle.

**Kabul ölçütü** — Pod değişimi ve ölçekleme sonrasında aynı takip ve alarm ayarları korunur. Deneme kayıtları merkezde birer kez görünür. Farklı kümelerde veya namespace'lerde aynı adı taşıyan kaynaklar birbirine karışmaz. Yetkisiz kaynakların verileri gösterilmez. Test alarmı açılır, iyileşince kapanır ve mevcut systemd ile Docker takipleri kesintisiz sürer.

## Faz 20.1 — Panelden Kubernetes erişimi

- HTTPS yönetici panelinde **Ajanı yönet → Kubernetes → Aç / Kapat** ile makineye doğrulanmış SSH bağlantısı kur. Açarken namespace ve ajan adını doğrula.
- Yerel kubeadm kümesinde yalnızca ilgili namespace için okuma hesabı oluştur. Belirteci hedefte yenile. Yönetici ayarı ve Kubernetes belirteci merkeze gönderilmesin.
- Yeni ajan sürecinin envanterini doğrula. Elle kurulan bağlantıları koru. Kapatırken yalnızca bu kurulumun oluşturduğu izinleri geri al.

**Doğrulama** — Pilot makinede panelden tek bir namespace için verilen erişimle 18 Pod, 27 konteyner, 14 Deployment ve 2 DaemonSet listelendi. Yedi mevcut takip korundu. Yeni log takibi başlatılmadı. Belirteç değişirken ajan süreci aynı kaldı. Secret okuma, Pod içinde komut çalıştırma, başka namespace’te Pod listeleme ve Deployment silme reddedildi. Kapatma ve geri alma yalıtılmış testlerde sınandı.

## Faz 20.2 — Kubernetes kaynak görünümü

- Pod listesini namespace’e göre grupla. Aynı adlı kaynakları ayrı tut ve konteynerleri Pod kimliğiyle eşleştir.
- İş yükleri ile konteynerleri ayrı görünümlerde sun. Kaynak araması, klavye erişimi ve dar ekran desteğini koru.
- Merkezi arşivdeki son uygulama logunun zamanını göster. Üst kaynak takip ediliyorsa ilgili arşive bağlantı ver. Envanter görüntülemek yeni bir takip başlatmasın.

## Faz 21 — Merkez ve veri koruma

- Her yeni SQLite bağlantısında yabancı anahtar denetimini ve beş saniyelik bekleme süresini etkinleştir. İptal ve bağlantı yenilenmesini dosya tabanlı testle doğrula.
- Go 1.26.12 ile derle. Ajan paketini aynı kaynak ve araç sürümünde depo revizyonundan bağımsız üret.
- Bildirim hedefi kaydedilemezse işlemi geri al ve bekleyen teslimleri koru.
- Maske kurallarını genişlet. Kapalı maske için uyarı göster. Kayıtlı tercihlere ve geçmiş loglara dokunma.

## Faz 22 — Log toplama ve disk sağlığı

- Uzun satırları işaretle. Kubernetes önceki konteyner akışında kaybolan logları diğer akışlardan ayır.
- Merkezin üç defa aynı kaydı reddetmesi hâlinde geçersiz veriyi şifreli olarak ayır. Saat farkını ve ayrılan kayıt sayısını göster.
- Ajan başına disk alarmı, merkez depolama durumu ve süre sınırlı çok gruplu otomatik temizlik ekle.

## Faz 23 — Alarm kalitesi

- Seviye bildirimlerini öncele. Türkçe metin araması, kurallar ve yerel analizde aynı harf dönüşümünü kullan.
- Değişken değerleri gruplamayı, hata izlerini birleştirmeyi ve mesajdan çıkarılan kritik kayıtları istisnalarla yönetmeyi kaynak başına seçilebilir yap.
- 500 farklı sipariş numarasını tek alarm ve tek açılış bildirimiyle işle. Arşivde tüm kayıtları koru.

## Faz 24 — Panel ve sorgular

- Diskli merkezde güncel arşivi ayrı salt okunur havuzdan sorgula. Yenilemelerde süren aramayı koru.
- Filtreleri sayfa adresine yaz. Saat aralığı, eşleşme vurgusu, son tespite göre sıralama, alarm seviyesi ve toplu çözüm sun.
- Erişilebilir adları ve alan kenarlıklarını düzelt. Sürümlü panel dosyalarını önbelleğe al ve sıkıştır.

## Faz 25 — Bildirim teslimi

- Aynı türde bağımsız, adlandırılmış hedefleri boş yönlendirme kapsamıyla oluştur. Var olan şifreli kayıtları, kapsamları ve teslimleri koru.
- Telegram hız sınırına uy. Aynı hedefe bekleyen açılışları özetle. İsteğe bağlı imzalı webhook sun.
- Başka bir makinede çalışan HTTPS sağlık denetleyicisini ve systemd zamanlayıcısını paketle. Gerçek alıcı ve dış makine kurulumu işletmeciye aittir.

## Faz 26 — Oturum ve sunucu güvenliği

- Hesap ve IP başına giriş sınırlarını birlikte uygula. Yalnızca tanımlı vekillerden aktarılan adresleri kabul et.
- İsteğe bağlı iki adımlı doğrulama, tek kullanımlık kurtarma ve oturum iptali sun.
- Merkez için systemd kısıtları ve HSTS ekle. TLS dosyalarını oturumu kesmeden yenile. GPU ajanının izinlerini koru.

## Faz 27 — Veri ömrü ve bakım

- Geçmiş türlerine ayrı saklama süreleri ver. Çıkarılan ajanı açık onayla sil. Eski bağlantılar için numaraları yeniden kullanma.
- Çalışan veritabanından doğrulanmış SQLite yedeği al. Günlük zamanlayıcıyı paketle. Ayrı anahtarla geri yüklemeyi test et.
- SSH parmak izi kontrolünü koruyarak kurulum ve bakımda özel anahtarı destekle. İmzalı ajan paketleri için Faz 38 yönergelerini izle.

## Faz 28 — Kalite denetimleri ve kılavuzlar

- `scripts/check.sh` ile yerel ve GitHub denetimlerini birleştir. Yarış denetimini, bağımlılık ve kod analizini, Python, TypeScript, Playwright, TLS ve belge kontrollerini çalıştır.
- SSH kurulum önkoşullarını, kimlik kontrolünü, parola istemini ve aktarım sonucunu komut çalıştırmayan yerel bir eşle test et. Bildirimlerde kanal sınırları ve anahtarların geri yüklenmesini kontrol et.
- Başarısız kanal yazma ve yavaş arama testlerini sürekli çalıştır. Bağlantı kesintisinde aynı uyarıyı tek kez göster. İstemcinin iptal ettiği sorguları veritabanı hatası olarak kaydetme.
- Biçimi `web/.prettierrc` ile sabitle. Kurulum, işletim ve sorun giderme kılavuzlarını ayrı paketle. Linux paketlerine [MIT lisansını](LICENSE) ve üçüncü taraf lisans metinlerini ekle.

## Faz 29 — Giriş güvenliği, hesap kurtarma ve maskeleme

- Farklı adreslerden aynı hesaba yapılan başarısız girişleri birlikte sınırla. Daha önce giriş yapmış adreslerin parola, ikinci adım ve IP denetimlerini koru.
- Doğrulama cihazı ve kurtarma kodu kaybolursa merkez kapalıyken yalnızca seçilen hesabın ikinci adımını kaldır. İşlemi denetim günlüğüne yaz. Hata halinde tüm işlemi geri al.
- Kimlik bilgisi maskelemesi açıkken uygulama anahtarlarını, Slack webhook adreslerini ve yaygın Redis, SSH ve curl komutlarındaki parolaları gizle. Eski kayıtlara ve kayıtlı tercihlere dokunma.

## Faz 30–35 kabul ölçütleri

- **30** — Paketle kurulan merkezde yedeklerin yaşı, boyutu ve son doğrulama sonucu görülebilir. Başarısız yedek eskileri silmez. Disk doluluğu ve yedekleme hatası ayrı izlenir.
- **31** — Güncel olmayan ajanlar seçilebilir. İlk grupta envanter doğrulanmadan dağıtım ilerlemez. Ajan kimliği ve takipleri korunur.
- **32** — İzin verilen dosyalarda yeniden başlatma, yeniden adlandırma ve kısaltma davranışı test edilir. Erişim kapsamı açıkça sınırlandırılır.
- **33** — Ölçümler namespace ve pod ile eşleştirilir. Ölçüm kaynağı ya da izin eksikse nedeni gösterilir.
- **34** — Aynı yükte sorgu gecikmesi, disk kullanımı ve yeni kayıt alımı temizlik öncesinde ve sırasında karşılaştırılır.
- **35** — Birlikte görülen alarmlar dayanaklarıyla sunulur. Müşteri grupları birbirinden ayrı kalır. Model kapalıyken kural tabanlı alarmlar çalışır.

Her faz testlerden sonra ayrı olarak commit edilip gönderilir.
