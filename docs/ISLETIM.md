# Logscope işletim rehberi

[Logscope](../README.md) · [Kurulum](KURULUM.md) · [İşletim](ISLETIM.md) · [Sorun giderme](SORUN-GIDERME.md) · [API](API.md)

## 1. Günlük kullanım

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

Panel bir sorgunun yanıtını beklerken son veriyi gösterir. Güncelleme 30 saniye gecikirse uyarı verir. Sorgu 45 saniyede zaman aşımına uğrar. **Yenile** bekleyen sorguyu iptal edip hemen tekrar dener. **Log arşivi**, **Canlı loglar** veya **Alarmlar** açıkken aynı menüye tekrar basarsanız filtreler sayfa adresinde korunur.

Ajan, [journalctl](https://www.freedesktop.org/software/systemd/man/latest/journalctl.html) ile birime ait kayıtları ve [docker logs](https://docs.docker.com/reference/cli/docker/container/logs/) ile konteynerin standart çıktı ve hata akışını okur. Önce journald önceliklerini, ardından JSON `level` veya `severity` bilgisini ve düz metin eşleşmelerini kullanır. Örnek tetikleyiciler `ERROR`, `FATAL`, `panic` ve `OutOfMemory`. Aynı kaynak, önem derecesi ve mesaj için tekrarlar tek açık alarmda sayılır. Çözülen hata yinelenirse yeni alarm açılır. Yeni sürümde aşağıdaki ayarlarla bu davranışı kaynak başına değiştirebilirsiniz.

### Sistem ölçümleri

Yeni Linux ajanı, log seçiminden bağımsız olarak yaklaşık 10 saniyede bir makine ölçümlerini merkeze yollar. **Ajanlar → Sistem ölçümleri** görünümünde birden fazla disk veya GPU varsa en yüksek kullanım gösterilir. Bir makineyi seçerek disk bölümünü veya GPU’yu değiştirebilirsiniz.

![Örnek ajanların kaynak kullanımını karşılaştırma](metrics-list.png)

| Ölçüm | Nasıl okunur? |
|---|---|
| CPU | Tüm mantıksal işlemcilerin iki örnek arasındaki kullanım yüzdesi. Boşta geçen süre ve G/Ç beklemesi kullanım dışında kalır. |
| RAM | [Linux çekirdeğinin](https://docs.kernel.org/filesystems/proc.html) bildirdiği toplam bellekten `MemAvailable` çıkarılır. Kullanım ve toplam kapasite birlikte görünür. |
| Disk | Kök dizin ve desteklenen yerel bölümler. Kullanılan alanın kullanılan ve kullanıcıya açık boş alan toplamına oranı, `df` gibi yukarı yuvarlanır. Ayrılmış bloklar nedeniyle kullanılan ve boş alanın toplamı kapasiteden küçük olabilir. %90 ve üzeri panelde vurgulanır. Bu uyarı bildirim göndermez. |
| NVIDIA GPU | [NVML](https://docs.nvidia.com/deploy/nvml-api/latest/api/group__nvmlDeviceQueries.html) ile GPU kullanım yüzdesi, sıcaklık ve kullanılan/toplam GPU belleği ayrı ayrı okunur. Kullanımın sıfır olduğu bir anda bellekte hâlâ model bulunabilir. Desteklenmeyen ölçümler boş gösterilir. |

**Geçmiş** görünümünde son 1, 6 veya 24 saati seçin. Merkez her UTC dakikasındaki son örneği saklar. Grafikte sırasıyla 1, 5 ve 15 dakikalık aralıkların son değerleri gösterilir. Anlık zirveler örnekler arasında kalabilir. Grafikte bir noktayı seçerek, klavyede yön tuşlarını kullanarak veya **Ölçüm tablosu** bölümünü açarak zamanı ve değeri okuyabilirsiniz.

**Disk alarmı** için ajan ayrıntısında **Sistem ölçümleri → Disk → Disk doluluğu alarmı** bölümünü açın. Yönetici açılış ve kapanış yüzdelerini, bekleme süresini ayarlayabilir. Başlangıçta kapalıdır. Önerilen ayarlarda 10 dakika boyunca en az %90 dolu kalan her bölüm için ayrı alarm açılır. Bölüm %85’in altına düştüğünde kendi alarmı kapanır. Ajan ölçüm gönderirken bir bölüm 24 saatten uzun süre görünmezse alarmı **İzleme durduruldu** olarak kapanır. İyileşme bildirimi gönderilmez. Merkezde **Veri koruma** ekranında SQLite ile WAL boyutunun toplamını ve diskteki boş alanı görebilirsiniz.

![Makinedeki ölçümler ve işlemci kullanım geçmişi](metrics.png)

Ajan çevrimdışıysa veya 35 saniyedir ölçüm gelmediyse panel son veriyi **Güncel değil** olarak işaretler. Eksik aralıklar grafikte boş kalır. GPU okunamadığında diğer ölçümler ve log takibi sürer. Eski ajanlar log toplamaya devam eder. Sistem ölçümleri için önce merkezi, sonra ilgili makinedeki [ajan ikili dosyasını](#kalıcı-docker-takibi) güncelleyin.

[NVIDIA sürücü sağlığını ve ajan izinlerini kontrol edin](SORUN-GIDERME.md#nvidia-sürücü-sağlığı).

### Canlı loglar

**Canlı loglar** ekranı filtrelere uyan son 100 kaydı gösterir. Merkez yeni logları veritabanına yazınca ekrana gönderir. Ajanın kaynağı okuma ve merkeze aktarma süresi bu gecikmeye dahildir. En son eklenen satır alttadır. Gecikmeli gelen bir kaydın olay saati önceki satırdan daha eski olabilir.

![Canlı log ekranında sistem servisleri ve Docker kayıtları](live.png)

- Ajanı seçtikten sonra kaynağı, log seviyesini veya mesajı süzün. **Arşivde aç** ve **Canlı izle** arasında geçerken bu dört filtre korunur. Tarih aralığı arşive özgüdür.
- **Duraklat** ile veya yukarı kaydırarak görüntüyü sabitleyin. Yeni eşleşmeler sayılır, arşiv ve alarmlar çalışmaya devam eder. **Devam et** sizi en sona götürür. Arada 100'den fazla kayıt geldiyse daha eskilerine arşivden ulaşabilirsiniz.
- **Satırları sar** uzun metinleri alt satıra geçirir. Bir kayda tıklayarak tam metni açabilir ve kopyalayabilirsiniz. Klavyede ok tuşları kayıtlar arasında, **Home** ve **End** listenin başı ve sonu arasında geçiş yapar. **Enter** ayrıntıyı açar, **Escape** kapatır.
- **Bağlı** ifadesi tarayıcının merkezle bağlantısını gösterir. Ajan çevrimdışıysa veya seçilen kaynak artık envanterde yoksa ekran ayrıca uyarır. Otomatik Docker geçişinde açık ekran aynı kaynağı izlemeyi sürdürür.
- Sekme arka plana geçtiğinde bağlantı kapanır. Tekrar görünür olduğunda veya ağ geri geldiğinde akış son alınan konumdan devam eder. Sunucu yeniden başlarsa tekrar oturum açın.

Canlı log akışı mevcut Linux ajanlarıyla çalışır. Ters vekil kullanıyorsanız `/api/v1/logs/stream` için yanıt tamponlamasını kapatın ve okuma zaman aşımını 10 saniyelik bağlantı kontrolünden uzun tutun.

### Kalıcı Docker takibi

**Ajanlar → makine → Docker** bölümünde konteyner adına tıklayın. **Konteyner yeniden oluşturulduğunda takibe devam et** seçeneği varsayılan olarak açıktır. İlk kez log toplamak için yine **Takip et** düğmesine basın. Takibi bıraktığınız kaynaklar kendiliğinden açılmaz.

![Docker takip ayarları ve aynı servisin kimlik değişikliği](docker-tracking.png)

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

**Yönetici olarak bağlamak için** HTTPS panelinde **Ajanlar → makine → Ajanı yönet → Kubernetes → Aç** seçin. Eski sürümde önce **Ajanı güncelle** işlemini tamamlayın. Mevcut namespace adını ve SSH bilgilerini girin, parmak izini doğrulayın ve onay için ajan adını yazın. Hedefin yerel kubeadm kontrol düzlemi olması gerekir. [Panelden erişim ve elle kurulum](KUBERNETES.md#panelden-erişim) bölümünde gereksinimler ve kapatma adımları yer alır.

**Kubernetes** sayısı iş yüklerini, Pod’ları ve konteynerleri birlikte sayar. Yeni izin verilmesiyle yalnızca envanter gelir. Loglar için **Takip et** seçin.

**Ajanlar → makine → Kubernetes** ekranı Pod’ları namespace başlıkları altında toplar. Başlığa dokunarak grubu daraltın. Pod’un solundaki ok konteynerleri, adı ise ölçümleri ve Kubernetes olaylarını açar. **Son log** sütunundaki zamana tıklayarak arşive gidin. Yeni bir takipte ilk satır gelene kadar **Log bekleniyor** görünür.

![Bir namespace içindeki örnek Pod listesi](kubernetes.png)

- Tüm replikaları izlemek için **İş yükleri** sekmesinden **Deployment** seçin ve örneğin `face-engine` satırında **Takip et** düğmesine basın. Pod yenileme ve ölçeklemede aynı kural korunur.
- Tek bir Pod veya konteyner seçimi Pod UID’sine bağlıdır. Yeni bir Pod aynı adı kullansa bile eski takibin kayıtlarına eklenmez.
- Arşiv ve canlı akışta **Kayıt türü → Kubernetes olayları** seçeneğini kullanabilirsiniz. Ayrıntı ekranında Pod ve konteyner bilgisi korunur.
- **Alarm kuralı → Genel** üzerinden bekleme süresini ve beş dakikadaki yeniden başlatma eşiğini ayarlayın. Eksik ölçümler nedenleriyle gösterilir.

Kubernetes erişimi isteğe bağlıdır. [Salt okunur hesap, ajan ayarları ve ölçümler](KUBERNETES.md) kılavuzunu izleyin. Her kümeyi veya müşteri erişim sınırını ayrı bir ajan kimliği ile bağlayın. `Kubernetes 0` görülmesi ajanın henüz envanter bildirmediği veya izin verilen alanda kaynak bulunmadığı anlamına gelebilir.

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

**Devam satırlarını birleştir** seçeneği yeni ajanda, aynı okuma aralığında en fazla iki saniye arayla gelen girintili satırları ve hata izlerini birleştirir. Python `Traceback` sonundaki `KeyboardInterrupt` gibi istisnalar ve Go `panic` sonrasındaki goroutine çağrıları da tanınır. Bir grup en fazla 128 satır ve 512 KiB olur. Kubernetes olayları, farklı konteynerler ve yeniden başlayan konteynerin önceki akışı ayrı kalır. İki seçenek de başlangıçta kapalıdır.

Kaynağın bildirdiği seviye önceliklidir. Merkez JSON (`levelname`, `log.level` ve sayısal Pino seviyeleri dahil), logfmt, klog ve satır başındaki seviye etiketlerini tanır. Açık seviye yoksa HTTP erişim kayıtları ve Türkçe dahil hata ifadeleri değerlendirilir. Örneğin `Failed to connect to 192.168.1.5` satırındaki IP adresi HTTP durum kodu sayılmaz. Satır **Hata** olarak kaydedilir. Arama, metin kuralları ve yerel analiz `I İ ı i` harflerini eşdeğer kabul eder.

### Alarmları inceleme ve çözme

Liste en son tekrarlanan alarmı üstte gösterir. Seviye, durum, tür, ajan, kaynak ve metinle süzebilirsiniz. **Alarm seç** ile birden fazla açık log alarmını işaretleyip **Seçilenleri çöz** düğmesine basın. Onaydan önce sayıyı kontrol edin. Kullanıcı yetkisi veya seçimdeki bir alarmın durumu değişirse hiçbir alarm çözülmez. Her çözüm ayrı denetim kaydı oluşturur. Sağlık alarmları iyileşme ölçümünü bekler.

### Koşul grupları ve istisnalar

Ödeme isteği 5xx yanıtı aldığında, uygulama mesajı bilgi seviyesinde yazsa bile alarm açmak için **Alarm kuralı → Koşullar** bölümüne gidin.

1. **Grup ekle** ile bir grup açın. **Tümü (VE)** seçiliyken ilk koşulu **Metin içerir** yapın ve `checkout` yazın.
2. **Koşul ekle** ile **Regex** seçin ve `status=5[0-9]{2}\b` girin. İki koşulun da aynı mesajda gerçekleşmesi gerekir.
3. **Hariç tut → İstisna ekle** ile `healthcheck` metnini ekleyin.
4. **Kuralı dene** bölümünde `INFO checkout status=503` ve `ERROR checkout status=503 healthcheck` satırlarını tek tek deneyin. İlk satır özel alarm açar, ikincisi yalnızca arşive girer. Deneme sırasında örnek saklanmaz, alarm açılmaz ve bildirim gönderilmez.
5. **Kaydet** ile kuralı uygulayın. **Log arşivi** içinde bir kaydı açarak alarm dışında kalma nedenini görebilirsiniz.

![Checkout isteklerindeki 5xx yanıtlarını izleyen ve healthcheck kayıtlarını hariç tutan kural](rules.png)

| Kural modu | Yeni kayıtlara etkisi |
|---|---|
| **Ek eşleşme** (varsayılan) | Hatalar mevcut eşiğe tabidir. Basit metin veya koşul gruplarıyla eşleşen bilgi ve uyarı kayıtları da alarm açar. |
| **Yalnızca eşleşenler** | Sadece gruplardan geçen hatalar eşiğe sayılır. Eşleşen bilgi ve uyarı kayıtları hemen alarm açar. **Genel** bölümündeki basit metin saklanır ve bu modda kullanılmaz. |

**Seviyesi açıkça kritik olan kayıtlar her iki modda da hemen alarm açar.** Koşullar bölümünde kritik seviyesi yalnızca mesajdan çıkarılmış kayıtlar için istisnaları ayrıca etkinleştirebilirsiniz. Diğer seviyelerde tek bir istisna eşleşmesi alarmı ve eşik sayımını engeller. Kuralı sonradan değiştirmek arşivi, geçmiş alarm kararlarını veya sağlık takibini değiştirmez.

**Tümü (VE)** ve **En az biri (VEYA)** seçeneklerini hem grup içinde hem gruplar arasında kullanabilirsiniz. Aynı kayıt birden çok koşulu sağlasa da bir kez sayılır. Bir kaynakta en fazla 6 grup, grup başına 6 koşul ve ayrıca 8 istisna tanımlanabilir. **Metin içerir** büyük ve küçük harf ayrımı yapmaz. Regex bu ayrımı yapar. Örneğin `(?i)timeout` hem `timeout` hem de `TIMEOUT` ile eşleşir.

### Sistem sağlığı

![Örnek servis ve konteyner kesintileri](health.png)

**Alarmlar** ekranında **Sistem sağlığı** filtresini seçin. **Ajan bağlantısı**, **GPU sürücüsü**, **Disk doluluğu**, **Servis durumu**, **Docker durumu** ve **Kubernetes sağlığı** filtreleriyle listeyi daraltabilirsiniz. **Kapananlar** önceki kesintileri gösterir. Ajan ayrıntısındaki açık sağlık alarmı bağlantısı listeyi o makineye göre süzer.

| Denetim | Alarm açılır | Alarm kapanır |
|---|---|---|
| Ajan bağlantısı | Daha önce bağlanan ajandan 60 saniye boyunca geçerli envanter veya log paketi alınmazsa | İlk geçerli envanter ya da log paketi geldiğinde |
| GPU sürücüsü | NVML sürüm uyuşmazlığı bildirirse veya çalışan sürüm diskteki modül ya da sistem NVML sürümünden farklıysa | Sürüm farkı görülmeden geçerli GPU ölçümü geldiğinde |
| Disk doluluğu | İzlenen bölüm belirlenen süre boyunca açılış eşiğinde veya üzerinde kalırsa | Bölümün doluluğu kapanış eşiğinin altına düştüğünde. Her bölüm bağımsız değerlendirilir. |
| systemd servisi | İzlenen servis iki ardışık kontrolde durmuş, başarısız veya envanterden kaybolmuşsa | Aynı birim yeniden etkin olduğunda |
| Docker konteyneri | İzlenen konteyner iki ardışık kontrolde çalışmıyorsa veya envanterde yoksa | Mevcut veya otomatik eşleşen yeni konteyner çalıştığında |
| Kubernetes sağlığı | İzlenen kaynakta hata nedeni, süre veya yeniden başlatma eşiği saptandığında | Aynı koşulun düzeldiği doğrulandığında |

Merkez ilk açılışta ajanlara 60 saniye tanır ve ardından bağlantıları beş saniyede bir denetler. İlk bağlantıyı bekleyen ajanlar için alarm açılmaz. Ajan çevrimdışı kaldığında altındaki kaynakların son durumu korunur. Erişilemeyen envanter tek başına kaynak kesintisi sayılmaz. Aralarında en az bir dakika olan iki ölçüm birleştirilmez. systemd'nin etkin kabul ettiği `exited` durumundaki tek seferlik servisler çalışmasını tamamlamış sayılır.

Kaynak sağlığı takiple birlikte varsayılan olarak açılır. Zamanlanmış işler gibi sürekli çalışması gerekmeyen kaynaklar için **Alarm kuralı** içindeki **Servis durduğunda alarm aç** veya **Konteyner durduğunda alarm aç** seçeneğini kapatın. Bu ayar log aktarımını etkilemez. Takibi veya sağlık denetimini kapatmak mevcut kesintiyi **İzleme durduruldu** olarak arşivler ve bekleyen kesinti bildirimlerini iptal eder.

Her kesinti tek alarm açar. Sağlık alarmlarını merkez otomatik kapatır. Log eşiği, hatırlatma veya sessizlik süresi bu alarmlara uygulanmaz. Eşleşen etkin kanallar açılışı ve ardından doğrulanmış iyileşmeyi alır. Kaynağı sessize almak o kaynağın dış bildirimlerini de durdurur. Ajan bağlantısı ve GPU sürücüsü alarmları makineye aittir ve birbirinden bağımsız kapanır. NVIDIA erişimi kapatılırsa açık GPU alarmı **İzleme durduruldu** olarak arşivlenir ve bekleyen bildirimleri iptal edilir.

**Geri dönüş** için eski ikiliyi yükseltilmiş veritabanıyla başlatmayın. Örneğin aynı makinede birden fazla disk alarmı açıksa tek alarm destekleyen eski sürüm veritabanını açamayabilir. Önce merkezi durdurun ve güncel veriyi koruyun. Önceki sürümün veritabanı yedeğini ve o yedeğin ayrı bildirim anahtarını birlikte geri yükleyin. Yedekten sonra gelen kayıtlar o kopyada bulunmaz.

**Sürüm yükseltme** öncesinde [veritabanını ve bildirim anahtarını yedekleyin](#yedek-ve-anahtar-yenileme). Merkez ilk açılışta alarm tablosunu tek işlemde günceller. Eski ajanlar aynı protokolle devam eder.

### Hata analizi

**Alarmlar**, **Log arşivi** veya **Canlı loglar** ekranında bir satırı açın. **Hata analizi → Analiz et** seçin. Sonuçta olası neden ve önerilen adımlar görünür. Bağlam varsa **İncelenen diğer kayıtlar** bölümünden hangi satırların kullanıldığını kontrol edebilirsiniz. **İptal et** isteği durdurur. **Yeniden analiz et** o sırada arşivde bulunan kayıtlarla yeni bir değerlendirme yapar.

Alarm analizinde **İlişkili alarmlar** görünürse eşleşme satırını açın. Aynı ajan veya müşteri grubunda beş dakika önce ya da sonra görülen en fazla beş alarmı, zaman farkını ve eşleşme nedenini görebilirsiniz. Örneğin bir sürücü uyumsuzluğu ile aynı makinedeki uygulama hatasını karşılaştırın. Birlikte görülmeleri tek başına neden-sonuç ilişkisi kurmaz. Bu karşılaştırma yerel model kapalıyken de çalışır.

![Örnek veritabanı alarmı, yerel model açıklaması ve maskelenmiş iki kayıt](analysis.png)

- **Yerel yapay zekâ** olası nedeni açıklar. Belirgin bir hata kalıbı veya sağlık alarmı varsa ona ait kontrol listesi kullanılır. Diğer hatalarda model, yakın uyarı ve hataların desteklediği listeler arasından seçim yapabilir. Önce günlükleri ve ölçümleri karşılaştırın. Model yanılabilir.
- **Kural tabanlı** sonuç model gerektirmez. Demo, olağan bilgi kayıtları, modelin kapalı veya meşgul olması, 35 saniyede yanıt vermemesi ya da yanıtın doğrulanamaması halinde panel sebebini belirtir.
- Analiz komut çalıştırmaz, alarm durumunu değiştirmez ve bildirim göndermez. Adımlar uygulamadaki sabit kontrol listelerinden gelir. Sonuçlar veritabanına kaydedilmez.

Merkez, seçili mesajdan en çok 640 karakter ve aynı kaynaktan önceki iki dakika ile sonraki bir dakika içinde en çok dört farklı satır kullanır. Her ek satır 180 karakterle sınırlıdır. Ajan bağlantısı ve GPU sürücüsü alarmlarında ek satır kullanılmaz. Analiz için parola, erişim anahtarı, e-posta, çerez ve özel alanlar yeniden maskelenir. Arşiv ayarları kapalıyken de bu kontrol uygulanır. Maskeleme her serbest metni tanıyamaz. Uygulamalarınızın loglara sır yazmasını önleyin.

#### GPU ve model seçimi

**Alarmlar → Analiz ayarları** ekranında çalışma modunu ve modeli seçip **Kaydet** düğmesine basın. Seçim tüm merkez için geçerlidir. **Denemeyi başlat** kayıtlı ayarla örnek bir veritabanı bağlantı hatasını inceler. Gerçek logları okumaz ve alarm açmaz. Model ilk istekte yüklenir. Yanıtta kullanılan işlemci, model ve geçen süre görünür.

![Analiz ayarları ve merkezdeki modelin GPU belleği](analysis-settings.png)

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

![Bildirim kanalları ve gönderim geçmişi](notifications.png)

HTTPS yönetici panelinde **Bildirimler** bölümünü açın. İlk kurulumda tüm kanallar kapalıdır. Bağlantı bilgilerini girip **Kaydet** seçin. **Test gönder** kayıtlı hedefe tek bir deneme gönderir. Durumu gönderim geçmişinde kontrol edin. Kanal kapsamını **Yönlendirme** ile belirleyin. Ardından **Düzenle → Otomatik bildirimleri aç → Kaydet** ile yeni alarmları etkinleştirin. Demo üzerinden dışarıya mesaj gönderilemez.

- **Telegram** için bot anahtarını ve sohbet kimliğini girin. Gruba botu ekleyin ya da birebir sohbeti başlatın. Gönderim [Telegram Bot API](https://core.telegram.org/bots/api#sendmessage) üzerinden yapılır.
- **E-posta** için SMTP adresini, portu, tek gönderen ve tek alıcı adresini girin. [STARTTLS](https://pkg.go.dev/net/smtp#Client.StartTLS) veya doğrudan TLS gerekir. Kimlik doğrulamalı sunucularda kullanıcı adı ve PLAIN uyumlu parola veya uygulama parolası kullanın.
- **Webhook** bir HTTPS adresine JSON gönderir. Yönlendirme takip edilmez. Alıcının 2xx yanıtı başarılı sayılır. Yeniden denemelerde aynı `Idempotency-Key` değeri kullanılır. [Örnek istek](API.md#bildirimler) API belgesindedir.

Açılış, hatırlatma, elle kapanış ve otomatik kapanış olayları gönderilir. Mesajda ajan ve kaynak adı, seviye, tekrar sayısı ve tanımlıysa merkez bağlantısı yer alır. Disk bildirimlerinde bölüm adı ve doluluk oranı da yer alır. Her hedefin gönderim sırası ayrıdır. Bir hedefin yanıtı beklenirken diğerlerine gönderim sürer. Ham log metni gönderilmez. Son 50 gönderim panelde görünür. Hatalı alarm gönderimleri 15 saniye, 1 dakika ve 5 dakika sonra yeniden denenir. Telegram hız sınırı dışında test gönderimleri tekrarlanmaz. Merkez yeniden başlarsa sıradaki işler devam eder. Alıcı yanıt vermeden bağlantı koparsa tekrar teslim mümkündür. Kanal değişikliği veya kaldırma, eski hedef için sırada bekleyen gönderimleri iptal eder.

Özel ağdaki SMTP veya webhook sunucusu için merkezde `LOGSCOPE_NOTIFY_PRIVATE_HOSTS` değişkenine izin verdiğiniz tam hedef adlarını veya özel IP adreslerini virgülle ayırarak yazın. Örneğin `LOGSCOPE_NOTIFY_PRIVATE_HOSTS=posta.example.internal,hooks.example.internal`. Servis kurulumunda `/etc/logscope/server.env` dosyasını kullanıp merkezi yeniden başlatın. Özel hedefler için de geçerli TLS sertifikası gerekir. Loopback ve bağlantı yereli adresleri kabul edilmez.

### Müşteri başına bildirim hedefi

**Yeni hedef türü → Hedef ekle** bölümünden örneğin **Ankara** ve **İzmir** için iki ayrı Telegram hedefi tanımlayın. Her hedefte **0 kural → Müşteri grubu** ile ilgili grubu ve alarm türlerini seçin. Önizleme ile kapsamı doğrulayın. **Düzenle** bölümünden otomatik gönderimi açın. Yeni hedef başlangıçta hiçbir gruba gönderim yapmaz. Önceden tanımlı üç kanalın bağlantıları ve kuralları korunur. Aynı müşteriye iki hedef eşleşirse ikisine de gönderilir.

- Telegram’da aynı hedef için 30 saniye içinde sırada biriken en az üç açılış, en çok 20 alarm içeren bir özete dönüşür. Özet ilk üç farklı ajan ve kaynak adını ve yapılandırılmışsa tüm alarmlara giden panel bağlantısını gösterir. Disk bildirimleri, kapanışlar, testler ve hatırlatmalar ayrı gönderilir. HTTP 429 alındığında `retry_after` kadar beklenir. Belirtilmemişse 30 saniye, en çok bir gün beklenir. Bu bekleme hata denemesi sayılmaz.
- Webhook ayarında en az 32 baytlık rastgele bir **İmza anahtarı** tanımlayabilirsiniz. Aynı anahtarı alıcıya güvenli şekilde aktarın. Panel anahtarı tekrar göstermez. [İmza doğrulama sözleşmesi](API.md#webhook-imzası).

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

İzleyici dakikada bir `/healthz` yanıtını denetler. Eksik veya bozuk HTTP yanıtı da başarısız sayılır. Üç ardışık başarısızlıkta `down` ve düzelince `recovered` olayı gönderilir. JSON gövdesinde `service`, `event` ve aynı açıklamayı taşıyan Slack `text` ile Discord `content` alanları bulunur. Gönderim başarısız olursa bir sonraki kontrolde güncel durumu yeniden değerlendirir. Merkezdeki Telegram ayarlarını ve anahtarları kullanmaz.

### Bildirim yönlendirme

Yönetici olarak **Bildirimler** ekranında ilgili kanalın **Yönlendirme** düğmesini açın. Filtre varsa aynı düğme kural sayısını gösterir. Varsayılan **Tüm alarmlar** seçeneği, gruba atanmamış ajanlar dahil her makineyi kapsar. Merkez güncellendiğinde mevcut kanallar bu davranışı korur. Ajan güncellemesi gerekmez.

Örneğin `face-engine` hatalarını webhook üzerinden, GPU sorunlarını e-posta ile almak için şu adımları izleyin.

1. Webhook için **Yalnızca kurala uyanlar → Tek kaynak** seçin. Ajanı ve takip ettiğiniz `face-engine` konteynerini seçin. **Log hatası**, **Kritik log** ve **Docker durumu** kutularını işaretleyip kaydedin.
2. E-posta için **Yalnızca kurala uyanlar → Müşteri grubu** seçin. Grubu seçip **GPU sürücüsü** kutusunu işaretleyin. Diğer makineleri de kapsamak için **Tüm ajanlar** seçeneğini kullanabilirsiniz.
3. **Yönlendirmeyi dene** üzerinden bir ajan, kaynak ve alarm türü seçip **Sonucu göster** düğmesine basın. Panel her kanalın eşleşmesini, kanalın açık olup olmadığını ve varsa sessize alma veya bakım durumunu gösterir. Bu işlem alıcıya mesaj göndermez. Gerçek bağlantı denemesi için **Test gönder** kullanılır.

![Bir Docker kaynağı için bildirim yönlendirme kuralları](notification-routing.png)

**Her kanal bağımsızdır.** Webhook için kural tanımlamak Telegram veya e-posta kapsamını değiştirmez. Bir kanala 32 kurala kadar ekleyebilirsiniz. Herhangi bir kural eşleşirse o kanala tek bildirim hazırlanır. Bir kaynağa ait kural ajanın bağlantı veya GPU alarmlarını kapsamaz. Filtreleri kaldırmak için **Tüm alarmlar** seçeneğine dönün ve kapsam genişlemesini onaylayın.

- Filtreleri kanal bağlantısını kurmadan önce kaydedebilirsiniz. Kanalı silip tekrar bağladığınızda filtreler korunur. Bir kanal türüne birden fazla hedef eklenebilir. Merkez, kuralları her hedef için ayrı uygular.
- Müşteriye özel bir alıcı için **Müşteri grubu** seçin. Aynı kanaldaki diğer kurallar da bağımsız olarak gönderime izin verir. Gruptan ajan çıkarıldığında veya filtre değiştiğinde kapsam dışı kalan bekleyen gönderimler iptal edilir. Gönderimine başlanmış bir mesaj alıcıya ulaşabilir.
- Yeni bir kural geçmiş alarmları yeniden göndermez. Kaynak sessize alma ve [planlı bakım](#planlı-bakım) geçerliliğini korur. Kurallar log toplamayı veya alarm oluşumunu değiştirmez.

### Planlı bakım

Yönetici olarak **Bildirimler → Planlı bakım → Bakım planla** yolunu izleyin. Bu işlem yalnızca merkezdeki bildirimleri etkiler. Ajanı güncellemeniz gerekmez. Loglar, ölçümler ve alarmlar kaydedilmeye devam eder.

1. Ajanı ve kapsamı seçin. Örneğin `face-engine` konteynerini yenileyecekseniz yalnızca onu seçin. Aynı makinedeki diğer servislerin, GPU’nun ve ajan bağlantısının bildirimleri devam eder. Makineyi yeniden başlatacaksanız **Tüm ajan ve kaynakları** seçeneğini kullanın.
2. **Hemen** veya **İleri tarih** seçin. Başlangıcı önümüzdeki 365 gün içinde tarayıcınızın yerel saatiyle belirleyebilirsiniz. Süre 1 dakika ile 7 gün arasındadır. İsterseniz yalnızca yöneticilerin görebileceği kısa bir not girin.
3. Bitiş saatini kontrol edip **Bakımı başlat** veya **Planı kaydet** seçin. Aynı hedefte çakışan planlara izin verilmez. Henüz başlamayan planı **İptal et**, süren bakımı **Bitir** ile sonlandırabilirsiniz. **Bakım geçmişi** son 20 işlemi gösterir.

![Örnek ajanlar için etkin ve ileri tarihli bakım planları](maintenance-windows.png)

Bakım sırasında açılıp kapanan alarm için sonradan mesaj gönderilmez. Yeni alarm açık kalırsa bakım bitince eşleşen her etkin kanala güncel tekrar sayısıyla tek açılış bildirimi gönderilir. Önceden bildirilmiş bir alarmın kapanışı ve bekleyen yeniden denemeler bakım sonrasında devam eder. Bakım sırasında hatırlatmalar birikmez. Kaynağın kalıcı sessize alma ayarı korunur.

Planlar merkez yeniden başlasa da geçerlidir. **Test gönder** işlemi bakım sırasında da çalışır. Bakım başlamadan gönderimine başlanmış bir mesaj alıcıya ulaşabilir.

### Dosya takibi

Önce merkezi, ardından Linux ajanını güncelleyin. Makine yöneticisi `sudo systemctl edit logscope-agent.service` ile yalnızca okunması gereken dosyaları tanımlar.

```ini
[Service]
Environment='LOGSCOPE_LOG_FILES=["/var/log/uygulama/worker.log","/var/log/uygulama/web.log"]'
```

`sudo systemctl restart logscope-agent.service` sonrasında **Ajanlar → makine → Dosyalar** bölümünde tam yolu doğrulayın ve **Takip et** seçin. Yolları panelden değiştirmek mümkün değildir. En fazla 64 benzersiz mutlak `.log` yolu, Linux `openat2` desteği ve ajan hesabına dosyada okuma, üst dizinlerde geçiş izni gerekir. Sembolik bağlantılar, özel dosyalar ve jokerler kabul edilmez. Döndürülen dosyada okuma izninin korunduğunu denetleyin. Ev dizinleri ile özel geçici dizinler servis kısıtlarına tabidir.

İlk başarılı okuma dosyanın sonundan başlar. Zaman bilgisi satırın okunduğu aralıktır. Yarım satır tamamlanana kadar bekler. Bir turda en çok 500 satır okunur. 2 MiB sınırını aşan satır kısaltılır. Ajan dosya kimliğini, konumunu ve konumdan önceki en çok 64 baytın özetini izler. Dosya `.1` adına taşınmışsa eski kimlik ve özet eşleştiğinde kalan satırları okur, ardından yeni dosyayı başından izler. Kısaltma veya içerik değişikliğinde başa döner. Hızlı ardışık rotasyon, hemen sıkıştırma veya iki tur arasında silinen satırlar için eksiksiz okuma garantisi yoktur. Dosya erişim alarmları servis durumu yönlendirmesine dahildir.

### Sıralı ajan güncellemesi

HTTPS yönetici panelinde **Ajanlar → Ajan sürümleri** seçin. Ortak SSH kullanıcı adı ve parola kullanan en fazla altı makineyi işaretleyin. Kayıtlı SSH kimliği olmayan veya özel anahtar gerektiren makineleri önce tekil **Ajanı yönet** ekranından güncelleyin. Paket ve çalışan dosya özetlerini, adresleri ve parmak izlerini kontrol edin.

Panel, listedeki ilk makineyi günceller. Her adımda SSH kimliği yeniden sorgulanır. Yeni süreç, beklenen paket ve servis envanteri doğrulanmadan sonraki makine başlamaz. Pencereyi kapatmak sırayı durdurur. Başlamış bir işlemin sonucunu ajan geçmişinden okuyun. Belirsiz sonuçta otomatik tekrar yoktur. Parola yalnızca aktif sıra boyunca bellekte kalır.

## 2. Verilerin saklanması ve sınırlar

**Log arşivi → Veri koruma** (`#protection`) ekranı tüm ajanların merkezi arşivini yönetir. Arşivdeki arama ve kaynak filtreleri bu işlemlere uygulanmaz. Değişiklik için yalnızca merkezi güncellemeniz yeterlidir. Demo modunda ayarları ve temizliği kaydetmeden deneyebilirsiniz.

![Geçici örnek arşivde temizleme ve maskeleme önizlemeleri](protection.png)

### Büyük arşiv ölçümü

`LOGSCOPE_ARCHIVE_ROWS=250000 go test ./internal/api -run '^TestArchiveLoad$' -count=1 -v` komutu geçici SQLite dosyasında aynı yükü temizlik kapalıyken ve çalışırken dokuzar kez ölçer. Son 24 saatin ilk sayfası, 100 satırlık yazma, veritabanı ve WAL boyutu, temizlik süresi ve kalan satır sayıları denetlenir. Her iki turda toplam 1.800 yeni satır korunmalıdır.

250 bin sentetik kayıtta bir yerel çalıştırmanın ortanca sonuçları aşağıdadır. Süreler makineye ve kayıt dağılımına bağlıdır. Nadir metin aramaları ve eski sayfalar daha geniş tarama gerektirebilir.

| Ölçüm | Önce | Faz 34 |
|---|---:|---:|
| İlk sayfa | 198,29 ms | 0,25 ms |
| Temizlik turunda ilk sayfa | 200,67 ms | 0,37 ms |
| 100 kayıt yazma | 0,46 ms | 0,32 ms |
| Temizlik turunda 100 kayıt yazma | 7,79 ms | 2,38 ms |
| 2.000 satır temizleme | 8,50 ms | 12,38 ms |
| Yükleme sonrası veritabanı | 75.038.720 bayt | 75.059.200 bayt |
| Son turdan sonra veritabanı ve WAL | 81.139.800 bayt | 80.608.152 bayt |

Otomatik temizlikte bir aday grubu en fazla 500 satırlık yazma işlemlerine ayrılır. Her işlemden önce politika sürümü ve korunan kayıt aralığı yeniden kontrol edilir. İşlem sayısı arttığı için temizliğin toplam süresi uzayabilir. Elle onaylanan küme tek işlemde silinir.

### Saklama ve temizlik

**Otomatik temizlik başlangıçta kapalıdır.** Ekrandaki 30 gün ilk önizleme önerisidir. Kurumunuzun politikası belirlenene kadar loglar süresiz kalır.

1. **Saklama süresi** alanına 1–3650 arasında tam gün girip **Önizle** düğmesine basın. Merkez saatinden bu kadar 24 saatlik süre çıkarılır. Yalnızca bu sınırdan önce oluşan loglar kapsama girer. Gecikmeli gelen eski loglar da kapsama girebilir.
2. Silinebilir kayıt sayısını, geçici olarak korunanları ve ilk gruptaki mesaj boyutunu kontrol edin. Önizleme beş dakika geçerlidir. [Yedeğinizi](#yedek-ve-anahtar-yenileme) doğrulayın.
3. **Şimdi temizle** yalnızca önizlenen ilk grubu siler. Sonraki grup için yeniden önizleme ve onay gerekir. **Otomatik temizliği aç** ise sonraki kayıtları da kapsayan kalıcı bir karar verir. İki işlem de ayrıca onay ister.
4. Otomatik temizlik her dakika en eski kayıtlardan başlar. Üç saniyelik süre dolana veya uygun kayıt kalmayana kadar ayrı gruplar işler. Grup başına en fazla 2.000 log ve 16 MiB mesaj işlenir. Süreyi değiştirmek için yeni süreyle önizleyip **Süreyi güncelle** düğmesini kullanın. **Otomatik temizliği kapat** sonraki silmeleri durdurur. Paneli kapatmak veya ekran güncellemelerini duraklatmak temizliği durdurmaz.

Yarım kalan paketler ve kayan hata eşiği için gereken loglar, okuma konumu ilerleyene kadar korunur. Temizlik logları ve onlara bağlı istisna işaretlerini kaldırır. **Alarm metinleri ve geçmişi, bildirimler, ölçümler, kaynaklar, yerel günlükler ve yedekler korunur.** Bu nedenle eski bir alarmın ilgili logları artık arşivde bulunmayabilir.

**Geçmiş saklama süreleri** bölümünde çözülen alarmlar, biten teslimler ve denetim olayları için ayrı gün sayıları belirleyip onaylayın. Varsayılan `0` süresiz saklar. Otomatik temizlik her dakika kayıt türü başına en fazla 2.000 satır işler. Açık alarmlar, bunların teslimleri, bekleyen bildirimlere bağlı alarmlar ve devam eden işlemler korunur. Alarm silinirse daha uzun saklanan teslimin alarm bağlantısı kaldırılır.

**Çıkarılan ajanlar** bölümünde arşiv adını numarasıyla birlikte yazarak yalnızca o ajanın merkezdeki arşivini kalıcı olarak silebilirsiniz. Bekleyen teslim veya bakım varsa işlem durur. Denetim olayları kendi saklama ayarına bağlıdır. Ayrı yedekler ve hedef makine değişmez. Önce güncel yedeği kontrol edin.

500 log, alarm veya teslimden ya da 8 MiB log metninden büyük arşivler arka planda silinir. İşlem onaylandığında geri alınamaz. Silinen log sayısı ajan satırında gösterilir. Diğer kayıtlar kendi grupları işlenene kadar okunabilir. Sayfayı kapatmak işlemi iptal etmez. Merkez yeniden başlarsa bekleyen iş kaldığı yerden devam eder. Bekleyen teslim, bakım veya arşiv kimliğinde değişiklik algılanırsa silme duraklar ve merkez yeniden dener. Denetim günlüğünde tamamlanma durumunu kontrol edin.

Önizlenen bayt sayısı mesajların toplamıdır. SQLite boşalan sayfaları yeniden kullanabilir, dosya boyutu hemen küçülmeyebilir. Bu işlem fiziksel güvenli silme sağlamaz. Merkez otomatik olarak [VACUUM](https://www.sqlite.org/lang_vacuum.html) çalıştırmaz. Disk kapasitesini ve yedek saklama süresini ayrıca izleyin.

### Mesaj maskeleme

Yeni kurulumda parola ve erişim anahtarı maskelemesi açıktır. Kayıtlı ajanı olan bir merkezi yükselttiğinizde ilk ayarlar kapalı gelir. Önceden kaydedilmiş ayarlar sonraki güncellemelerde korunur.

- **Parolalar ve erişim anahtarları** yaygın `password`, `parola`, `şifre`, `token`, `access_token`, `api_key`, `client_secret` ve `Authorization` alanlarını, Bearer ve Basic değerlerini ve bağlantı adreslerindeki kullanıcı bilgilerini hedefler. `DB_PASSWORD`, `DB_PASS`, `DB_ŞİFRE`, `SECRET_KEY`, `ENCRYPTION_KEY`, `passphrase`, `spring.datasource.password` ve `dbPassword` gibi adları, Cookie başlıklarını, JWT, AWS anahtar kimlikleri, `mysql -p`, `mysqldump -p` ve `mysqladmin -p` parola değerleri ve aynı mesajdaki PEM özel anahtar bloklarını da gizler. `APP_KEY`, `SECRET_KEY_BASE`, Slack webhook adresleri ve `redis-cli -a`, `redis-cli --pass`, `sshpass -p`, `curl -u`, `curl --user` ile verilen kimlik bilgileri de bu kapsamdadır. Özel komut biçimleri, kodlanmış değerler ve ayrı kayıtlara bölünen sırlar için kaynakta maskeleme kullanın.
- **E-posta adresleri** seçeneği yaygın e-posta biçimlerini gizler. **Ek alan adları** bölümüne örneğin `customer_id, session_id` yazın. En fazla 16 alan seçilebilir. Alan adlarında büyük ve küçük harf ayrımı yapılmaz.
- Uydurma bir logla **Maskelemeyi dene** seçin. Örnek sunucuya gönderilir, arşive yazılmaz. Örneğin iki seçenek de açıksa `ERROR token=ornek user=ada@example.org` mesajı `ERROR token=*** user=***` olur. Sonucu kontrol edip **Maskelemeyi kaydet** düğmesine basın.

Seviye ve kurallar, merkezde gelen özgün mesajla değerlendirilir. Arşivde, canlı akışta, aramada ve yeni alarm metninde maskelenmiş sonuç kullanılır. Aynı kaynakta maskelendikten sonra aynı görünen hatalar tek alarmda gruplanabilir. Ayarı kapatmak gizlenen değerleri geri getirmez. Daha önce kaydedilmiş loglar, alarmlar, kaynak bilgileri ve yedekler değişmez.

Maskeleme, `alan=değer`, `alan: değer` ve JSON içindeki metin alanları gibi bilinen yazım biçimlerini tarar. Serbest metindeki her sırrı, kodlanmış değerleri veya her kişisel veriyi bulamaz. Kaynak uygulamanın hassas veri yazmasını önleyin ve kendi log biçimlerinizi sınayın. [OWASP günlükleme rehberi](https://cheatsheetseries.owasp.org/cheatsheets/Logging_Cheat_Sheet.html#data-to-exclude) hangi verilerin günlüklerden çıkarılacağını değerlendirmenize yardımcı olur.

### Diğer sınırlar

- Merkezdeki `/var/lib/logscope/logscope.db` dosyası envanteri, izleme tercihlerini, arşivi ve alarmları saklar. Veritabanını, yedekleri, paneli ve yönetici hesabını koruyun. Demo verileri bu dosyaya yazılmaz.
- Merkez ve ajan saatlerini eşitleyin. [Yerel log kuyruğu](KURULUM.md#yerel-log-kuyruğu) yalnızca ajanın okuyup kaydettiği paketleri korur. Kaynakların kendi saklama süresini beklenen kesintilere ve yoğunluğa göre ayarlayın.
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

Çıktı `/var/lib/logscope-backups` altındadır. Zamanlayıcı merkezin açık olmasını gerektirir. Yedekleri başka bir depoya taşıyıp kurumunuzun saklama politikasını uygulayın. Paketin zamanlayıcısı `-keep-backups 7` ile yalnızca bu işin `daily-*.db` kopyalarını döndürür. Özel dizin 0700 izinli olmalı ve canlı veritabanını içermemelidir. Yeni kopya doğrulanamazsa eskiler korunur. Elle alınan yedekler rotasyona girmez.

**Veri koruma** sayfası `LOGSCOPE_BACKUP_DIR` dizinindeki kopyaların yaşını, boyutunu ve son denemeyi gösterir. Paket yükseltirken hem merkez hem yedek birimini güncelleyin. İlk denemeden sonra 36 saati aşan, kayıp veya başarısız yedeklerle merkezde %10 ve altındaki boş alan için **Genel bakış** ve **Alarmlar** sayfalarında birbirinden bağımsız yönetici uyarıları görünür. Bu yerel uyarılar dış kanallara gönderilmez. Disk tamamen dolduğunda da haber almak için merkez dışındaki denetleyiciyi kullanın. Ayda bir kez ağ bağlantısı kapalı ayrı bir deneme ortamına veritabanını, ayrı saklanan anahtarı ve aynı sürüm paketi geri yükleyin. Merkezde oturum açıp bir ajanı, bir takip seçimini ve bilinen bir arşiv kaydını kontrol edin. Deneme kopyasını canlı ajanlara ve bildirim hedeflerine bağlamayın.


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
