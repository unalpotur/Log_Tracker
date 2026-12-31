# Logscope paneli

Operatörün ilk sorusu hangi Linux makinesinin müdahale gerektirdiğidir. Ajan satırları ve açık alarmlar öne çıkar. Ayrıntıda hangi hizmetlerin takip edildiği, arşivde hangi kayıtların bir hataya eşlik ettiği, alarm ekranında ise nelerin hâlâ açık olduğu görülür.

- Uzun süre açık tutulan izleme ekranı için Data terminal, seçim 318367122. Yeniden seçim yapılmadı.
- Koyu nötr zeminde daha koyu veri yüzeyleri, tek çizgili seçim, turkuaz kayıt grafiği ve log satırlarından türetilmiş işaret. Renkler durum metniyle birlikte kullanılır. Public Sans uygulamayla gelir. Kimlikler ve log içerikleri eş aralıklıdır.
- Ajan adı, IP, çevrimiçi durumu ve son bağlantı merkezi envanterden gelir. Bir makinede yüzlerce servis, sıfır ya da çok sayıda konteyner olabilir. Takip sayısı seçilen kaynakların toplamıdır.
- Ajan yönetimi makine başlığından açılır. Sürüm ve en son işlem önce, geçmiş işlemler açılır listede gösterilir. Her işlemin etkisi düğmenin altında açıklanır. Kaldırma, ajan adının yazılmasını gerektirir. Yalnızca merkezden çıkarma seçeneği çevrimdışı ajanlarda görünür. Kaldırılanlar ayrı bir filtreyle bulunur ve geçmişe salt okunur erişim sunar.
- NVIDIA ve Docker satırlarında ayrı Aç ve Kapat düğmeleri bulunur. Erişim durumu metinle gösterilir. Bilinmeyen izin kapalı gibi gösterilmez. GPU izni ve sürücü sonucu ayrı tutulur. SSH ile anahtar yenileme ve Docker izni verme adımları makine adıyla onaylanır. Pencere kapandığında odak açan düğmeye döner.
- Log sayısı ve zaman grafiği aynı zaman aralığından hesaplanır. Hata sayıları ile tekrarı birleştirilmiş açık alarm sayıları farklı ölçümlerdir. Kaynak boşsa kurulum eylemi yerini korur. Örnekler sadece bellekteki demo modunda oluşur.
- Bilgisayarda dar gezinme şeridi ve geniş veri alanı, telefonda etiketli alt gezinme ve tek sütun. Klavye odağı görünür, iletişim pencereleri Escape ile kapanır.
- Emil Kowalski'nin sık işlemde anlık yanıt ilkesiyle log satırları ve filtreler hareket etmez. Jakub Krehel'in kısa geri bildirim yaklaşımı yalnızca seyrek kullanılan pencerelere uygulanır. Klavyede ve azaltılmış hareket tercihinde geçiş yoktur.
- Canlı loglarda saat, seviye, ajan, kaynak ve mesaj tek satırda başlar. Telefonda mesaj alt satıra geçer. Son kayıt altta kalır. Yukarı kaydırmak ve ok tuşlarıyla gezinmek listeyi sabitler. Bağlantı ve bekleyen kayıt sayısı metinle gösterilir. Ekran okuyucu bağlantı durumunu duyurur, her yeni mesajı seslendirmez.
- Docker satırında adın altındaki ayar simgesi ve metin, takip biçimini gösterir. Dar telefonda kısa kimlik gizlenir. Konteyner adına tıklanınca tam kimlik, varsa Compose bilgisi, otomatik takip tercihi ve değişiklik geçmişi açılır.
- Sistem ölçümleri aynı ölçekli yüzde çubuklarıyla karşılaştırılır. Dört sütun dar ekranlarda ikiye iner. Yüksek disk doluluğu metinle de belirtilir. Güncel olmayan değerler işaretlenir, eksik ölçümler sıfır kabul edilmez. Tek serili grafikte kesintiler boş kalır. Ok tuşlarıyla seçim ve aynı verilerin tablo görünümü bulunur. Ölçüm yenilenirken animasyon oynatılmaz.
- GPU ölçümü ile sürücü sağlığı ayrı gösterilir. Sürüm farkında karşılaştırma listesinde Bakım, makine ayrıntısında metinli uyarı ve GPU alarmları bağlantısı görünür. Okunabilen sürümler kaynağıyla gösterilir. Ekran okuyucuya bakım durumu duyurulur. Kullanım yüzdesi yenilenirken odak ve hareket değişmez.
- Log arşivinden açılan Veri koruma ekranında kayıt sayıları ve geçerli ayarlar üstte kalır. Saklama ve maskeleme ayrı ayrı düzenlenir. Dar ekranlarda bu bölümler alt alta gelir. Önizleme tek başına kayıt değiştirmez. Tek seferlik silme ve otomatik temizlik farklı onay metinleri kullanır. İşlem düğmesi ancak onay kutusu işaretlenince etkinleşir.

## Kontrol notları

1440, 768 ve 390 piksel ekran görüntüleri incelendi. İlk turda küçük metinler büyütüldü ve telefonda satırlarla tekrarlanan sütun adları kaldırıldı. Ajan satırı dar ekranlarda bağlantı ve adres bilgilerini bir alt satıra taşır. Klavyeyle kapanan iletişim kutuları odağı açan düğmeye geri verir. Ayrı tarayıcı testleri 320–1440 piksel, yatay görünüm, büyütülmüş yazı ve azaltılmış hareket tercihlerini kapsar.

Genel bakışta toplam log ile grafiğin Tümü sayısı aynı dilimlerden, açık alarm sayısı aynı envanter sorgusundan gelir. Ajan kalmadığında eylem alanı kurulum adımını gösterir. Yatay ölçekte saatler, yedi günlük görünümde günler kullanılır. İki çizgi üst üste bindirilmez. Geniş ekranda grafik ve son alarmlar aynı hizada biter. Dar ekranda gezinme alta taşınır.

Kaynak taramasındaki iki biçim uyarısı bilinçli olarak korundu. Ham log satırları eş aralıklı yazılır, henüz bilinmeyen değerler uzun çizgiyle gösterilir. Tarayıcıda ölçülen son genel bakışta hata veya uyarı çıkmadı. Örnek ajanlar ve örnek kayıtlar yalnızca `internal/api/demo.go` içindedir. Kalıcı sunucuda kurulumdan sonra bunları temizlemek gerekmez.
