# Logscope API v1

Temel yol `/api/v1`. Canlı log akışı SSE, diğer yanıtlar JSON biçimindedir. İstek gövdelerinde `Content-Type: application/json` kullanın. Zamanlar UTC tabanlı Unix milisaniyesidir. Web paneli bunları tarayıcının yerel saatine çevirir.

## Panel oturumu

`POST /login` için `{"username":"ayse","password":"…"}` gönderin. Kurulum yöneticisi `admin` için eski `{"password":"…"}` biçimi de geçerlidir. Hatalı kullanıcı adı, parola veya devre dışı hesap aynı `401` yanıtını verir. Bir IP adresinden bir dakika içinde sekiz başarısız denemeden sonra `429` döner. Başarılı giriş sekiz saat geçerli, HttpOnly ve SameSite=Strict bir oturum çerezi döndürür. HTTPS bağlantısında Secure kullanılır. Sunucu yeniden başlayınca oturumlar sona erer. `POST /logout` oturumu iptal eder. `GET /healthz` API öneki olmadan ve çerez gerektirmeden veritabanı bağlantısını kontrol eder.

Bu Bash örneği çalışan yerel sunucuya bağlanır. `jq` ve `curl` gerektirir. Uzak sunucuda `base` değerini güvenilir HTTPS adresinizle değiştirin.

```bash
(
  set -eu
  base=http://127.0.0.1:8080/api/v1
  jar=$(mktemp)
  trap 'unlink "$jar"' EXIT
  read -rsp 'Yönetici parolası: ' password
  printf '\n'
  printf '%s' "$password" | jq -Rs '{password:.}' |
    curl --fail-with-body -sS -c "$jar" -H 'Content-Type: application/json' --data-binary @- "$base/login"
  unset password
  curl --fail-with-body -sS -b "$jar" "$base/overview?hours=24" | jq '.agents'
  curl --fail-with-body -sS -b "$jar" "$base/logs?level=error" | jq '.rows'
  curl --fail-with-body -sS -b "$jar" "$base/alarms?state=open" | jq '.rows'
  curl --fail-with-body -sS -b "$jar" -X POST "$base/logout"
)
```

İki adımlı doğrulama açıksa `POST /login` gövdesine `code` alanında güncel altı haneli kodu veya tek kullanımlık kurtarma kodunu ekleyin. Kurtarma doğrulamayı kapatır. Aynı IP’den aynı kullanıcı adına altı başarısız denemeden sonra o ikiliye artan bekleme uygulanır. IP başına ayrı bir sınır da vardır. `429` yanıtındaki `Retry-After` saniye cinsindendir.

Tanınmayan IP’lerden aynı hesaba son beş dakikada toplam 12 hatalı parola veya ikinci adım denemesi gelirse sonraki tanınmayan adresler `429` alır. Reddedilen `429` istekleri süreyi uzatmaz ve kurtarma kodunu tüketmez. Tüm giriş adımlarını tamamlayan son sekiz farklı istemci IP’si en fazla 30 gün yalnızca bu toplam sınırdan muaftır. Güvenilir vekilin kendi adresi bu listeye eklenmez. Sayaçlar ve tanınan adresler merkezin belleğindedir. [Hesap kurtarma](SORUN-GIDERME.md#hesap-kurtarma) yalnızca yerel komutla yapılır.

- `GET /session/mfa` oturum sahibinin `enabled` durumunu verir.
- `POST /session/mfa/setup` gövdesi `{"current":"…"}` olmalıdır. Dönen `secret` aynı oturuma beş dakika bağlı kalır.
- `PUT /session/mfa` için `{"enabled":true,"current":"…","code":"…"}` gönderin. Başarılı yanıttaki `recovery` yalnızca bir kez gösterilir. Kapatmak için `enabled` değerini `false` yaparak yeni bir uygulama kodu girin. Zaman adımı 30 saniyedir. Kullanılan adım kabul edilmez. Değişiklik diğer oturumları kapatır.

## Kullanıcılar ve müşteri kapsamı

`GET /session` ve `GET /overview` içindeki `user` alanı `{"id":3,"username":"ayse","role":"operator"}` biçimindedir. Kurulum yöneticisinin numarası `0` olur. Ajan nesnesinin `group` alanı müşteri adını, atama yoksa boş metin içerir. `installURL` yalnızca yöneticiye gösterilir. Ajanların Bearer anahtarları panel oturumu açmaz.

| Yetki | Uçlar |
|---|---|
| `viewer` | Kendi gruplarında genel bakış, ajan kaynakları ve ölçümleri, konteyner geçmişi, log arşivi, canlı akış ve alarmlar için `GET` istekleri. |
| `operator` | Aynı okuma izinleri, `PATCH /sources/{id}`, `POST /rules/preview`, log ve alarm analizi, log alarmı çözümü. |
| `admin` | Grup kısıtı olmadan tüm işlemler. Hesaplar, gruplar, kurulum ve bakım, anahtarlar, bildirimler, analiz ayarları, veri koruma ve denetim günlüğü bu role özeldir. |

Gruplar sunucuda, sayım ve sayfalama öncesi uygulanır. Kapsam dışı bir kimlik için arşiv ve alarm listeleri boş döner. Tekil kaynak, ölçüm, analiz ve çözüm uçları `404`, rolün izin vermediği işlem `403`, geçersiz oturum `401` döndürür. Grup ataması ajanın arşivini de kapsar. Merkezi kanallar varsayılan olarak tüm grupları kapsar. Yöneticiler [bildirim yönlendirme](#bildirim-yönlendirme) kurallarıyla kapsamı daraltabilir.

**Kişisel parola** — Kurulum yöneticisi dışındaki kullanıcılar `PUT /session/password` ile `{"current":"…","password":"…"}` gönderir. Yeni parola en az 4 karakter, en fazla 1024 bayt olmalıdır. İşlem başarılı olunca kullanıcının tüm oturumları kapanır. Kurulum yöneticisinin parolası `LOGSCOPE_PASSWORD` ile yapılandırılır.

**Hesap yönetimi** — Gerçek merkezde yönetici oturumuyla `GET /access` çağrısı yapın. Örnek yanıt aşağıdaki gibidir.

```json
{
  "version": 3,
  "users": [
    {"id": 0, "username": "admin", "role": "admin", "enabled": true, "groupIds": []},
    {"id": 1, "username": "ayse", "role": "viewer", "enabled": true, "groupIds": [1]}
  ],
  "groups": [{"id": 1, "name": "Ankara", "agentIds": [2, 5]}]
}
```

Değişikliklerde en son okunan `version` değerini gönderin. Başarı yanıtındaki `id` ve yeni `version` değerlerini sonraki istek için kullanabilirsiniz. Eski sürüm, mükerrer kayıt ya da atama çakışması `409` döndürür. Başarısız işlem önceki atamaları korur.

| Yöntem ve yol | İstek |
|---|---|
| `POST /access/groups`, `PUT /access/groups/{id}` | `{"version":3,"name":"İzmir","agentIds":[7]}`. Ajanların tam listesini verin. Başka grupta olan ajanı önce oradan çıkarın. |
| `POST /access/users`, `PUT /access/users/{id}` | `{"version":4,"username":"berk","role":"operator","enabled":true,"groupIds":[1,2],"password":"…"}`. Düzenlemede kullanıcı adı sabittir. Parola atlanır veya boşsa önceki değer korunur. |
| `DELETE /access/users/{id}`, `DELETE /access/groups/{id}` | `{"version":5}`. Kullanıcı önceden devre dışı bırakılmış, grup üyesiz ve ajansız olmalıdır. Yönlendirme kuralında kullanılan grubu silme isteği `409` döndürür. |

Kullanıcı adı 3–48 karakterden oluşur, İngilizce harf veya rakamla başlar. Devamında nokta, alt çizgi ve tire de kullanılabilir. Adlar küçük harfle kaydedilir. `admin` adı ayrılmıştır. Yönetici rolü için `groupIds` boş dizi olmalıdır. Diğer rollere boş dizi gönderilirse hiçbir ajan görünmez. Bir kullanıcı kendi rolünü ve hesap durumunu değiştiremez. Paylaşılan demoda `/access` ve `/session` uçları bulunmaz.

## Denetim günlüğü

`GET /audit` yalnızca gerçek merkezdeki `admin` rolüne açıktır. Geçersiz oturum `401`, diğer roller `403`, demoda bulunmayan uç `404` döndürür. Örneğin `GET /audit?category=monitoring&outcome=success&q=face-engine` çağrısı aşağıdaki biçimde yanıt verir.

```json
{
  "rows": [{
    "id": 92, "at": 1798723200000, "actorId": 3, "username": "ayse", "role": "operator",
    "ip": "192.0.2.10", "action": "monitoring.source", "targetId": 7,
    "target": "api-01 / face-engine", "detail": "Takip açık", "outcome": "success"
  }],
  "more": false
}
```

| İsteğe bağlı filtre | Anlamı |
|---|---|
| `category` | `session`, `access`, `agent`, `monitoring`, `notification`, `protection` veya `analysis` |
| `outcome` | `success`, `rejected`, `failed`, `running`, `pending` veya `interrupted` |
| `q` | Kullanıcı adı, hedef veya bağlantı IP’sinde düz metin araması. En fazla 512 bayt. |
| `from`, `to` | İşlemin başlangıç zamanı için Unix milisaniyesi. Başlangıç dahil, bitiş hariç. |
| `before` | Bu pozitif kayıt numarasından küçük kimlikler. `more=true` ise sonraki istek için son satırın `id` değerini kullanın. |

Her sayfada azalan `id` sırasıyla en fazla 100 satır gelir. Geçersiz tür, sonuç, zaman aralığı veya sayfa sınırı `400` döndürür. `action` işlem kodu, `detail` kullanıcıya gösterilen kısa özettir. `targetId` işlem türüne göre hesap, grup, ajan, kaynak, alarm veya deneme gönderimi kimliğidir. HTTP ile reddedilen ya da hata veren işlemlerde `status` bulunur. Başarısız girişte `actorId` değeri `null`, kullanıcı adı ve rol boştur. Kurulum yöneticisinin `actorId` değeri `0` olur.

Kurulum veya bakım başladığında `running` satırı açılır. Aynı satır sonuçlandığında `finished` zamanı ve sonuç değişir. `pending` doğrulanamamış sonuç, `interrupted` merkez yeniden başlarken bitmemiş iş anlamına gelir. Bu kayıtları değerlendirirken güncel sayfayı tekrar okuyun. Bildirim denemesinin `success` sonucu kuyruğa yazıldığını belirtir.

Günlükte oturum açma ve kapatma, parola değişiklikleri, yetki retleri ve panelde yapılan yönetim işlemleri yer alır. Rutin okumalar, önizlemeler, ajan veri akışı, otomatik temizlik, analiz sorguları, geçersiz oturumla yapılan istekler ve giriş hız sınırına takılan tekrarlar eklenmez. SQLite üzerindeki panel değişiklikleri denetim satırı ile aynı işlemde yazılır. Oturum olayları, retler ve harici model yöneticisinin ayar değişikliği ayrı yazılır. Bu son grupta veritabanına yazma hatası merkez servis günlüğünde bildirilir.

## Panel işlemleri

| Yöntem ve yol | İşlev |
|---|---|
| `GET /overview?hours=24` | Ajanlar, açık alarm sayısı, en son güncellenen dört açık alarm ve 96 zaman dilimi. `hours` için 1, 6, 24 veya 168. Genel ve ajan bazlı `healthOpen` sayıları açık alarmlara dahildir. |
| `POST /agents` | `{"name":"api-prod-01"}` ile bekleyen ajan oluşturur. Dönen `id` ve `token` alanlarından anahtar sadece bu yanıtta görülür. |
| `POST /agents/{id}/rotate` | Yeni anahtar üretir ve eskisini geçersiz kılar. |
| `GET /agents/{id}/maintenance` | Ajan paketi, SSH hedefi ve son on bakım işlemi. |
| `POST /agents/{id}/maintenance` | HTTPS yönetici oturumunda izinleri değiştirme, anahtar yenileme, güncelleme, onarım, kaldırma veya yalnızca merkezden çıkarma. |
| `GET /agents/{id}/sources` | Envanter, takip durumu, sağlık denetimi (`healthEnabled`), hata, okuma konumu, `rule`, `rules` ve `policy`. Gelişmiş kural yoksa `rules` alanı `null` döner. `present=false` son envanterde bulunmayan kaynaktır. |
| `PUT /agents/{id}/disk` | Yönetici, ölçüm yanıtındaki `diskPolicy` nesnesini günceller. Örnek gövde `{"version":0,"enabled":true,"high":90,"clear":85,"minutes":10}`. Sürüm çakışması 409 döner. |
| `GET /agents/{id}/metrics?hours=1` | Tek ajanın sistem ölçümleri. `hours` için 1, 6 veya 24. Varsayılan 1 saattir. |
| `PATCH /sources/{id}` | `{"tracked":true}` başlatır, `{"tracked":false}` bırakır. `rule`, `rules`, `policy` ve `healthEnabled` takip durumundan ayrı gönderilir. Docker için `followReplacements` tek başına veya bu iki istek türünden biriyle kullanılabilir. |
| `GET /sources/{id}/replacements` | Docker kaynağının en son 20 kimlik değişikliğini döndürür. Daha eski kayıtlar için son satırın `id` değerini `before` ile gönderin. |
| `POST /rules/preview` | Bir kural taslağıyla tek örneği değerlendirir. Yönetici veya operatör oturumu gerekir. Kaynak ayarı, log, alarm veya bildirim oluşturmaz. |
| `GET /protection` | Arşiv sayısı, en eski log, son temizlik ve iki ayar grubunun güncel sürümleri. |
| `POST /protection/mask-preview` | Örnek mesajı taslak ayarlarla maskeler. Veri yazmaz. |
| `PUT /protection/masking` | Yeni loglar için maskeleme tercihlerini kaydeder. |
| `POST /protection/preview` | Verilen süreye göre eski logları sayar ve ilk silme grubunu belirler. |
| `PUT /protection/retention` | Otomatik temizliği açar, süresini değiştirir veya kapatır. |
| `POST /protection/cleanup` | Onaylanan tek grubu siler. Otomatik temizlik ayarını değiştirmez. |
| `GET /logs` | `agent`, `source`, `level`, `events`, `q`, `from`, `to`, `before`, `id` filtreleri. Pozitif `id` tek bir tam kaydı seçer. Seviyeler `info`, `warning`, `error`, `critical`. Her satırın `exclusion` alanı kayıt anındaki dışlama nedenini belirtir. |
| `GET /logs/stream` | Canlı loglar için `text/event-stream`. Ajan, kaynak, seviye, mesaj ve yeniden bağlantı konumu desteklenir. |
| `POST /logs/{id}/analyze` | `{}` ile tek bir arşiv kaydının olası nedenini ve kontrol listesini getirir. |
| `GET /alarms` | `agent`, `source`, `level`, `state`, `category`, `id`, `q`, `before`, `beforeLast` filtreleri. `state` değerleri `open` (varsayılan), `closed` ve `all`. Kural alarmlarının seviyesi `custom`. |
| `POST /alarms/{id}/analyze` | `{}` ile açık veya kapanmış log ya da sağlık alarmını inceler. |
| `GET /analysis/settings` | Yerel modeller, kayıtlı tercih ve merkezdeki gerçek aygıt ile bellek durumu. |
| `PUT /analysis/settings` | Yönetici oturumunda çalışma modu ve model tercihini kaydeder. |
| `POST /analysis/test` | `{}` ile sabit örnek üzerinde kayıtlı ayarı dener. Arşiv kullanılmaz. |
| `POST /alarms/resolve` | Yönetici ve operatör, `{"ids":[12,15]}` ile 1–100 açık log alarmını tek işlemde çözer. Geçersiz liste 400, kapsam dışı veya kapanmış alarm 409 döner. |
| `POST /alarms/{id}/resolve` | Açık log alarmını çözüldü olarak işaretler. Açık sağlık alarmının elle kapatılması `409` döndürür. |

`agent` ve `source` sayısal kimliklerdir. `from` dahil, `to` hariçtir. `q` mesajda geçen metni arar. Arama Türkçe harf büyüklüğünü yok sayar ve `i İ ı I` harflerini eşdeğer kabul eder.

Log ve alarm listeleri en çok 100 satır döndürür. `more=true` ise sonraki sayfa için son satırın `id` değerini `before` ile gönderin. Loglar arşive ekleme sırasıyla, alarmlar son tespit zamanı ve kimlik azalan sırada listelenir. Alarmlarda aynı satırın `last` değerini de `beforeLast` olarak verin. Zaman grafiği ve son alarmlar kayıt zamanına göre hesaplanır. Gecikmiş aktarımlarda arşive ekleme sırası farklı olabilir.

## Hata analizi

Her iki uç da yönetici veya ilgili müşteri grubunda operatör oturumu ve `Content-Type: application/json` ile boş nesne (`{}`) bekler. Ajan anahtarı yeterli değildir. İstemci metin, komut, model adı veya sunucu adresi veremez. Eksik oturumda `401`, geçersiz gövdede `400`, bulunamayan kayıtta `404` döner. Kaynak log arşivden silinmiş olsa da mevcut alarm incelenebilir. Demo yalnızca kendi örnek kayıtlarıyla ve kurallarla çalışır.

`POST /api/v1/alarms/42/analyze` için örnek yanıt

```json
{
  "engine": "ai",
  "topic": "db_pool",
  "title": "Bağlantı havuzu dolu",
  "cause": "Veritabanı bağlantı havuzu dolmuş olabilir.",
  "steps": [
    "Aktif ve bekleyen bağlantı sayılarını havuz ve veritabanı sınırlarıyla karşılaştırın.",
    "Uzun süren sorguları ve bağlantıların işlem sonunda havuza dönüp dönmediğini inceleyin."
  ],
  "nearby": [
    {"time": 1798700000000, "level": "warning", "message": "Pool busy token=***"}
  ]
}
```

| Alan | Anlamı |
|---|---|
| `engine` | `ai` yerel modelden doğrulanmış biçimde alınan yorum, `rules` sunucudaki kurallarla yapılan değerlendirme. Her ikisi de HTTP 200 döner. |
| `reason` | Yalnızca `rules` için verilir. `disabled` yapılandırılmamış model, `demo` örnek ortam, `info` belirgin hata içermeyen bilgi satırı, `busy` başka bir analiz, `timeout` süre aşımı, `unavailable` bağlantı veya sunucu hatası, `invalid` reddedilen model çıktısı. |
| `topic`, `title` | Seçilen kontrol listesinin kodu ve başlığı. Özel bir liste bulunmazsa `unknown`. |
| `cause`, `steps` | Olası neden ve uygulamanın sunduğu sıralı adımlar. Yorum düz metindir, işlemler otomatik uygulanmaz. |
| `nearby` | Aynı kaynaktan, eskiden yeniye sıralı, maskelenmiş ek satırlar. Bağlam yoksa `[]`. |
| `related` | Yalnızca alarmda, eşleşme varsa en fazla beş kayıt. `id`, `agent`, varsa `source`, `message`, `time`, `deltaMs`, `count`, `level`, `topic`, `title`, `category`, `scope` ve `match` döner. |
| `execution` | Model yöneticisiyle başarılı analizde `model`, gerçek `device` (`gpu` veya `cpu`), yükleme dahil `durationMs` ve varsa `fallback`. |

Alarmın son görülme zamanının beş dakika öncesi ve sonrasındaki en yakın 80 diğer alarm incelenir. Adaylar aynı kaynaktan (`source`), aynı ajandan (`agent`) veya aynı müşteri grubundan (`group`) ve erişim kapsamında olmalıdır. Grupsuz ajanlar birbirleriyle eşleştirilmez. `match` benzer hata kalıbını (`pattern`), aynı bilinen hata türünü (`topic`), kaynak sağlığını (`source_health`) veya aynı makinedeki disk, GPU ya da ajan sorununu (`machine_health`) gösterir. `deltaMs` önceki alarmda negatif, sonrakinde pozitiftir. Model bu ek alarmlardan yalnızca zaman farkı, tür, kategori, seviye, tekrar sayısı, kapsam ve eşleşme nedenini alır.

Merkez log zamanını veya alarmın son görülme zamanını esas alır. Önceki 120 saniyeden iki, sonraki 60 saniyeden iki satıra kadar seçer. Her yönde en yakın 12 kaydı tarar. Tekrarları, filtrelenmiş ve istisna olarak işaretlenmiş satırları ek bağlamdan çıkarır. Ajan düzeyindeki alarmlarda kaynak aranmaz.

Seçilen mesaj 640, ek satırlar 180 karaktere kadar kullanılır. Merkez arşivdeki özel maskeleme alanlarını uygular. Analizde kimlik bilgileri ve e-posta maskelemesi daima açıktır. Model girdisinde ajan adı, IP adresi, kaynak adı veya anahtar için ayrı alan yoktur. Serbest metnin içindeki tüm hassas verilerin tanınacağı garanti edilmez.

Model için [yerel Unix soketi](ISLETIM.md#yerel-modeli-etkinleştirme) gerekir. Aynı anda tek istek modele iletilir. Merkez model çağrısından önce arşiv bağlantısını serbest bırakır ve yükleme dahil en çok 35 saniye bekler. Sonuç arşivlenmez. İstek alarm, bildirim ve takip durumlarını değiştirmez.

### Model ve aygıt seçimi

`GET /analysis/settings` yanıtı merkezdeki model yöneticisinden gelir. Ajanlardaki kartların bu seçimle ilgisi yoktur. Örnek yanıt

```json
{
  "state":"ready",
  "selection":{"mode":"auto","model":"qwen3.5-2b-q4km.gguf","version":1},
  "models":[{"name":"qwen3.5-2b-q4km.gguf","bytes":1280835840,"minAuto":2891448576,"minGPU":2354577664}],
  "gpu":{"name":"NVIDIA GeForce RTX 3050 6GB Laptop GPU","total":6442450944,"free":3192913920},
  "device":"gpu","ram":1076101120,"vram":1509949440,
  "last":{"device":"gpu","model":"qwen3.5-2b-q4km.gguf","durationMs":626}
}
```

- Bellek ve boyut alanları bayt cinsindendir. `minAuto` ve `minGPU` yükleme için gereken tahmini en düşük boş bellek değerleridir. `ram` model sürecinin RSS değeridir. `vram` süreç ve kart kimliği eşleştirilerek ölçülür. Eksik ölçüm gönderilmez.
- `state` için `idle`, `loading`, `ready`, `busy`, `missing` veya `error` döner. `idle` durumunda model yüklü değildir. Son tamamlanan isteğin aygıtı ve süresi `last` alanında bellekte kalabilir. `fallback` değeri `no_gpu` (kart yok veya erişilemiyor), `memory` (yetersiz GPU belleği) veya `cuda` (CUDA denemesi başarısız) olabilir.
- Model yönetimi yoksa yalnızca `state` döner. `disabled` soket ayarlanmamış, `external` eski doğrudan bağlantı, `unavailable` erişim hatası ve `demo` örnek ortam anlamındadır.

`PUT /analysis/settings` için `selection` içindeki güncel sürümü ve `models` listesindeki bir adı gönderin.

```json
{"mode":"gpu","model":"qwen3.5-2b-q4km.gguf","version":1}
```

Modlar `auto`, `gpu` ve `cpu` değerleridir. `gpu` da bellek veya CUDA sorununda CPU'ya döner. Geçerli değişiklik eski modeli bellekten çıkarır. Yanıtta güncel durum ve seçim gelir. Değişiklik sonraki analizde veya `POST /analysis/test` ile çalıştırılır. Deneme gövdesi `{}`, yanıtı log analiziyle aynı biçimdedir. İstemci dosya yolu, model adresi veya çalıştırma parametresi gönderemez.

Gerçek merkezde tüm uçlar yönetici oturumu ister. Demo değişiklik ve denemeyi `403` ile reddeder. Geçersiz seçim `400`, eski sürüm veya analiz sırasında ayar değişikliği `409`, yöneticiye kaydedilemeyen tercih `503` döndürür. `409` sonrasında güncel seçimi tekrar okuyun.

## Veri koruma

Yönetici oturumu gerekir. Tüm ajanlar aynı arşiv ayarlarını kullanır. Demo yalnızca okumaya ve önizlemeye izin verir. Ayar veya silme isteklerini `403` ile reddeder. `GET /protection` örneği aşağıdadır.

```json
{
  "retention": {"days":30,"automatic":false,"version":1},
  "masking": {"credentials":true,"email":false,"fields":[],"version":1},
  "total":10429,"oldest":1795680000000,
  "lastCleanup":0,"lastCount":0,"lastAuto":false
}
```

`oldest` boş arşivde, `lastCleanup` hiç silme yapılmadığında sıfırdır. `lastCount` ve `lastAuto` en son silinen grubun sayısını ve otomatik işlenip işlenmediğini belirtir. Her ayar grubunun bağımsız `version` değeri vardır. Ayar kaydı güncel nesneyi döndürür. Eski sürümle yapılan değişiklik `409` döndürür.

Yönetici için `GET /overview` yanıtında `center.diskLow` ve `center.backup` bağımsız merkez uyarılarıdır. `GET /protection` içindeki isteğe bağlı `backups` son denemenin `attempt` zamanını, `state` sonucunu ve `copies` listesini (dosya adı, Unix milisaniyesi ve bayt) içerir. Sonuç `inactive`, `running`, `verified`, `stale`, `missing`, `failed`, `rotation_failed` veya `unavailable` olabilir.

### Mesaj maskeleme

`POST /protection/mask-preview` için aşağıdaki gibi bir örnek gönderin. Mesaj en fazla 16 KiB olmalıdır. Bu istek log veya alarm oluşturmaz.

```json
{
  "masking":{"credentials":true,"email":true,"fields":["customer_id"]},
  "message":"ERROR token=ornek customer_id=42 user=ada@example.org"
}
```

Yanıt `{"message":"ERROR token=*** customer_id=*** user=***","changed":true}` olur. `PUT /protection/masking` gövdesi için `{"version":1,"credentials":true,"email":true,"fields":["customer_id"]}` gibi tam ayar gönderin. `fields` boş dizi olabilir. En fazla 16 benzersiz alan kabul edilir. Alan adları `[A-Za-z_][A-Za-z0-9_.-]{0,47}` biçimindedir ve metin olarak eşleştirilir. Eksik veya geçersiz ayar `400` döndürür.

İlk açılışta kayıtlı ajan varsa maskeleme kapalıdır. Yeni kurulumda yalnızca `credentials` açıktır. Kapsam, yeni olayların `message` alanıdır. Seviye, kural ve istisna kararı gelen metinle değerlendirilir. Arşiv, arama, canlı akış, yeni alarm metni ve mesaj bazlı gruplama maskelenmiş değeri kullanır. Kaynak kimliği ve `uid` ile tekrar kontrolü değişmez. Çalışma biçimi ve sınırlamalar [mesaj maskeleme bölümünde](ISLETIM.md#mesaj-maskeleme) açıklanır.

### Saklama ve temizleme

1. `POST /protection/preview` isteğiyle `{"days":30}` gönderin. Aralık 1–3650 tam gündür. `cutoff`, merkez saatinden `days × 86400000` milisaniye çıkarılarak hesaplanır. Yalnızca olay zamanı `cutoff` değerinden küçük olan loglar değerlendirilir.
2. Yanıtta `days`, `version`, `cutoff`, silinebilir toplam `eligible`, geçici olarak korunan `protected`, ilk gruptaki log sayısı `count` ve mesajların toplam bayt sayısı `bytes` döner. Gerçek oturumda `ticket` tek kullanımlıktır ve `expires` zamanına kadar beş dakika geçerlidir. Aynı oturumun sonraki önizlemesi öncekinin yerini alır. Demo onay bilgisi üretmez.
3. Kullanıcının seçimine göre aşağıdaki işlemlerden yalnızca birini uygulayın. Önizlemenin döndürdüğü sürümü, süreyi ve onay değerini kullanın.

| İşlem | İstek | Örnek gövde |
|---|---|---|
| Tek grubu silme | `POST /protection/cleanup` | `{"days":30,"version":1,"ticket":"…","confirm":true}` |
| Otomatik temizliği açma veya süre değiştirme | `PUT /protection/retention` | `{"days":30,"version":1,"automatic":true,"ticket":"…","confirm":true}` |
| Otomatik temizliği durdurma | `PUT /protection/retention` | `{"days":30,"version":2,"automatic":false}` |

`GET /protection` yanıtındaki `history` ve `retired` alanları ayrı saklama politikasını ve çıkarılmış ajanları döndürür. Gerçek merkezde yönetici aşağıdaki işlemleri yapabilir.

- `PUT /protection/history` için `{"version":1,"alarmDays":90,"deliveryDays":30,"auditDays":180,"confirm":true}` gönderin. Değerler 0–3650 gündür. Sıfır süre sınırını kaldırır. Çözülen alarmlar ile biten teslimler ve işlemler ayrı ayrı temizlenir. Açık alarm ve bekleyen teslim korunur.
- `POST /protection/purge` için `{"id":7,"removed":1734000000000,"confirmName":"pilot [#7]","confirm":true}` gönderin. Tam ad ve çıkarma zamanı güncel arşivle eşleşmelidir. Etkin ajan, bekleyen teslim veya bakım için `409` döner. Küçük arşivde silme tek işlemde biter ve `200 {"deleted":true}` döner. Büyük arşivde `202 {"queued":true}` kalıcı silme isteğinin kabul edildiğini belirtir. İşlem sürerken aynı kimlik için tekrar gönderim `409` döner. `GET /protection` içindeki ilgili `retired` satırında `purging`, o ana dek silinen log sayısı `deleted` ve yeniden deneme bekleniyorsa `retrying` görünür. Sıfır ve kapalı değerler atlanabilir. İş bittiğinde satır kalkar ve denetim kaydı başarılı olarak işaretlenir. Denetim kayıtları ve yedekler bağımsızdır.

Elle temizleme `{"deleted":2000}` gibi gerçek silme sayısını döndürür. Boş veya değişen ilk grup, farklı oturum, süresi dolmuş onay ya da değişmiş ayar için `409` alınır. Eksik onay veya geçersiz süre `400` döndürür. Otomatik temizlik, kayıttan sonraki dakika kontrollerinde yeni süresi dolan logları da işler.

`GET /protection` diskli kurulumlarda `storage` içinde `database` (WAL dahil), `total` ve `available` değerlerini bayt olarak döndürür. Otomatik temizlik dakikada bir, üç saniye boyunca gruplar işler. Her grupta en fazla 2.000 log ve 16 MiB mesaj işlenir. Okuma konumuna henüz işlenmemiş paketler ile etkin kayan hata penceresindeki kayıtlar korunur. Temizlik yalnızca logları ve ilgili istisna işaretlerini kaldırır. Silinen log kimlikleri yeniden kullanılmaz. Alarm metinleri, bildirimler, takipler ve sistem ölçümleri değişmez.

## Sistem ölçümleri

`GET /overview` içindeki her ajanın `metrics` alanı merkeze ulaşan son örnektir. Örnek yoksa `null` döner. Örnek, aşağıdaki `POST /agent/metrics` gövdesine merkezin eklediği `at` zamanını da taşır. Çevrimdışı ajanlarda veya 35 saniyeden eski örneklerde panel güncellik uyarısı gösterir.

`GET /agents/{id}/metrics?hours=6` yanıtında `agentId`, `start`, `end`, `interval` ve eskiden yeniye sıralı `samples` bulunur. Süreler milisaniyedir. Merkez 1, 6 ve 24 saatlik görünümlerde sırasıyla 1, 5 ve 15 dakikalık UTC aralıklarının son geçerli örneğini döndürür. Zaman eksenindeki boşluklar doldurulmaz. Ajan kayıtlı fakat verisi yoksa `samples: []`, kayıtlı değilse `404`, geçersiz aralıkta `400` döner.

## Kalıcı Docker takibi

Docker kaynaklarında `id` merkezdeki kalıcı kaynak numarası, `key` güncel konteyner kimliğidir. `GET /agents/{id}/sources` yanıtında `followReplacements` ve biliniyorsa `compose` da bulunur. Mevcut ve yeni Docker takiplerinde varsayılan otomatik eşleştirmedir. Tek seferlik Compose görevleri sabit kimlik kullanır.

- `PATCH /sources/7` için `{"tracked":true,"followReplacements":false}` yalnızca o kimliği izler. `{"followReplacements":true}` aynı kaynakta otomatik geçişi etkinleştirir. Tek başına bu ayar log toplamayı başlatmaz. systemd için gönderilirse `400` döner.
- Merkez yalnızca aynı ajanın tam envanterinde eski kimlik kaybolduğunda eşleştirme yapar. Kayıtlı Compose projesi ve servisi varsa ikisi de eşleşmelidir. Bu bilgi yoksa ad birebir eşleşmelidir. Yeni bir Compose kimliği öğrenildiğinde daha sonraki geçişlerde korunur.
- Birden fazla aday, rakip takipler, aynı servisin kalan başka bir kopyası veya hedefte geçmiş ya da ayar varsa geçiş bekler. Kaynaktaki `issue` nedeni gösterir. Geçişte yalnızca hiç kullanılmamış hedef envanter kaydı birleştirilir. Önceki `id`, `since`, `cursor`, arşiv, alarmlar, kurallar ve bildirimler korunur.

`GET /sources/7/replacements` örneğinde kimlikler okunabilirlik için kısaltılmıştır. API tam değeri döndürür. `method` değeri `compose` veya `name` olur. `at` merkezin değişikliği kaydettiği zamandır.

```json
{"rows":[{"id":1,"at":1798700000000,"oldKey":"2d2e4e830035","newKey":"b38b1ae0f388","oldName":"gateway-api-1","newName":"api-gateway","method":"compose"}],"more":false}
```

## Canlı akış

`GET /api/v1/logs/stream` panel oturumunun erişebildiği ajanlardan kayıt gönderir. Akış konumu yalnızca bu kapsamdaki kayıtlardan hesaplanır. Yukarıdaki Bash örneğinde çıkış satırından önce aşağıdaki komutla akışı izleyebilirsiniz. `--max-time` örneği 30 saniye sonra sonlandırır.

```bash
curl -fsSN --max-time 30 -b "$jar" "$base/logs/stream?agent=1&level=error" || test "$?" -eq 28
```

- İsteğe bağlı `agent` ve `source` pozitif kimliklerdir. `level` arşivdeki dört seviyeden birini alır. `q` en fazla 1024 bayttır. `before`, `from`, `to` ve `id` yalnızca arşiv sorgularında kullanılabilir. Geçersiz filtre ve konum HTTP 400 döndürür.
- İlk bağlantı son 100 eşleşmeyi artan kayıt kimliğiyle getirir. `reset: true` istemcinin listeyi değiştirmesi gerektiğini belirtir. Sonraki olaylar yeni kayıtları içerir. Akışa yalnızca veritabanı işlemi tamamlanan kayıtlar girer.
- Her SSE olayındaki `id` taranan son veritabanı konumudur. Filtrelerden dolayı ekranda görülen en büyük kimlikten ileride olabilir. Yeniden bağlanırken aynı filtreleri ve en son işlenen konumu `Last-Event-ID` başlığıyla veya `?after=123` ile gönderin. Başlık önceliklidir. `after=0` ilk kayıttan başlar. Konum veritabanının sonunu aşıyorsa yeni bir başlangıç listesi gelir.
- `data` içindeki `rows` en çok 100 satır taşır. Birikmiş eşleşmeler varsa `more: true` döner ve sonraki bölüm aynı bağlantıdan gelir. Boş akışta yaklaşık 10 saniyede bir konum bildirilir. Örnek bir kontrol iletisi aşağıdaki biçimdedir.

```text
id: 123
data: {"rows":[],"reset":false,"more":false}

```

Mesajlar akışta en çok 4096 baytlık UTF-8 önizlemelerle sınırlıdır. Arama tam mesajda yapılır. `truncated: true` ise tam mesajı almak için satırın kendi `id` değerini `GET /logs?id=...` adresinde kullanın. Her satırın ajan, kaynak, olay zamanı, seviye ve istisna bilgisi arşivle aynıdır.

Geçersiz oturum başlangıçta HTTP 401 döndürür. Açık akışta oturum sonlandığında merkez `signedout` olayı gönderip bağlantıyı kapatır. Tarayıcı istemcisi bu durumda akışı kapatmalı ve tekrar giriş istemelidir. Ağ hatalarında son işlenen konumdan yeniden bağlantı kurulabilir.

## Alarm ayarları

`GET /agents/{id}/sources` her kaynakta `policy` nesnesini döndürür. `PATCH /sources/{id}` için aşağıdaki örnek beş dakikada on hata eşiği, otuz dakikalık hatırlatma ve on beş dakikalık sessizlikte otomatik kapanma tanımlar.

```json
{
  "rule": "timeout",
  "policy": {
    "threshold": 10,
    "windowMinutes": 5,
    "repeatMinutes": 30,
    "quietMinutes": 15,
    "muted": false
  }
}
```

`policy` nesnesini tam gönderin. `threshold` 1–1000, `windowMinutes` 1–1440 ve diğer süreler 0–1440 arasında tam sayıdır. `repeatMinutes` ve `quietMinutes` için sıfır özelliği kapatır. `muted` yalnızca dış gönderimi durdurur. Eşik 1 ise önceki tekil hata davranışı geçerlidir. Daha yüksek eşikler aynı kaynağın `error` kayıtlarını olay zamanına göre birlikte sayar. Parçalı veride değerlendirme son paketle yapılır. `critical` kayıtlar eşiği beklemez. `rule` seviye dışı ek metin eşleşmesidir.

### Kaynak kuralları

`PATCH /sources/{id}` isteğinde `{"rule":"timeout"}` basit metni ayarlar, `{"rule":""}` temizler. Baş ve sondaki boşluklar çıkarıldıktan sonra sınır 200 bayttır. Gelişmiş kuralı değiştirirken `rules` nesnesinin tamamını gönderin. `{"rules":{}}` yalnızca grupları ve istisnaları temizler. Gönderilmeyen ayarlar korunur.

Aşağıdaki örnek, `checkout` ile bir 5xx yanıtının aynı kayıtta bulunmasını veya kaydın uyarı seviyesinde olmasını arar. `healthcheck` geçen mesajlar istisnadır.

```json
{
  "rules": {
    "mode": "extend",
    "join": "any",
    "groups": [
      {
        "join": "all",
        "conditions": [
          {"type": "contains", "value": "checkout"},
          {"type": "regex", "value": "status=5[0-9]{2}\\b"}
        ]
      },
      {
        "conditions": [{"type": "level", "value": "warning"}]
      }
    ],
    "exclude": [{"type": "contains", "value": "healthcheck"}]
  }
}
```

- `join` için `all` tümünün, `any` en az birinin eşleşmesini gerektirir. Varsayılan grup içinde `all`, gruplar arasında `any` değeridir. Bir mesaj birden fazla gruba uysa da tek kez işlenir.
- En fazla 6 grup, grup başına 1–6 koşul ve en fazla 8 istisna kabul edilir. Her değer en fazla 256 bayttır ve yalnız boşluk olamaz. `contains` harf büyüklüğünü yok sayar. `regex` Go düzenli ifade sözdizimini kullanır ve varsayılan olarak harf büyüklüğüne duyarlıdır. `level` sınıflandırma sonrası `info`, `warning`, `error` veya `critical` değerini karşılaştırır. İstisnalarda yalnızca `contains` ve `regex` kullanılabilir.
- `rules.normalize` gruplamayı, `rules.multiline` ajan tarafında devam satırlarını birleştirmeyi açar. İkisi de varsayılan olarak kapalıdır. `sync` yanıtındaki `multiline` alanı yeni ajanın çevrimdışı kuyruğuna da kaydedilir.
- Açıkça bildirilen `critical` seviyesi önceliklidir. Varsayılanı kapalı olan `rules.excludeInferred` seçeneği yalnızca mesajdan çıkarılan kritik seviyenin istisnalarla elenmesine izin verir. Diğer seviyelerde herhangi bir istisna eşleşirse kayıt arşivlenir, alarm açılmaz ve eşik artmaz. Sağlık denetimleri bu kurallardan bağımsızdır.
- Varsayılan `extend` modunda hatalar eşiğe tabidir. Bilgi ve uyarılar, `rule` veya grup sonucu eşleşirse `custom` alarmı açar. `filter` en az bir grup ister ve basit metni kullanmaz. Grup sonucunu geçemeyen kayıtları alarm ve eşik dışında tutar. Geçen hatalar eşiğe sayılır, geçen bilgi ve uyarılar `custom` alarmı açar.
- İstisnalar veya hataları süzen grup kuralları değiştiğinde eşik sayımı yeni kayıtlardan başlar. Açık alarmlar ve eski loglar korunur. `GET /logs` içindeki `exclusion` değeri istisna eşleşmesinde `excluded`, filtre dışı kayıtta `filtered`, diğerlerinde boş metindir. Tekrar gönderilen kaydın ilk kararı korunur.

### Kaydetmeden deneme

`POST /rules/preview` isteğine bir `message` (en fazla 16 KiB) ve isteğe bağlı `level`, `rule`, `rules`, `policy` gönderin. Seviye boşsa ajan paketlerindeki otomatik sınıflandırma çalışır. Kaydedilmiş kaynak ayarları okunmaz. Eşik verilmezse 1 kabul edilir.

```json
{
  "message": "INFO checkout status=503",
  "rules": {
    "groups": [{"conditions": [{"type": "regex", "value": "status=5[0-9]{2}\\b"}]}]
  }
}
```

Yanıt `{"level":"info","decision":"custom"}` olur. `decision` değeri `critical`, `error` veya `custom` ise anlık alarm kuralı uygulanır. `threshold` kaydın eşiğe sayılacağını bildirir. Deneme geçmiş kayıtları saymaz. `excluded`, `filtered` ve `none` için alarm açılmaz.

Geçersiz bir regex her iki uçta da HTTP 400 döndürür. `error` açıklamayı, `field` ise örneğin `group-0-1` ile ilk grubun ikinci koşulunu belirtir. Geçersiz istek mevcut ayarları değiştirmez.

## Kubernetes envanteri ve logları

`POST /agent/sync` ile tek ajana ait `cluster` nesnesi gönderilir. `name` kalıcı küme adıdır. `namespaces` listesinde sadece başarıyla okunan namespace’ler bulunur. `nodeInventory: true` düğüm listesinin başarıyla okunduğunu bildirir. `cluster.issue` kısmi hatayı taşır. Bir kapsam okunamadığında önceki sağlık alarmları bu gözlemle değişmez. `GET /overview` her ajan için `cluster` ve o an mevcut `kubernetes` kaynak sayısını döndürür. Bir küme yapılandırılmamışsa `cluster` değeri `null` olur. Kimlik dosyaları, erişim token’ı ve API adresi ajan tarafında kalır.

`GET /agents/{id}/sources` yanıtında `kind: "kubernetes"` kaynakları `kube`, son sunucu gözlem zamanı `observed`, `kubePolicy` ve `lastLogAt` alanlarını içerir. `lastLogAt` bu kaynak kimliğiyle arşivlenmiş son uygulama logunun Unix zamanıdır (milisaniye). Yalnızca Kubernetes olayı varsa veya hiç satır kalmadıysa sıfırdır. `cursor` okuma konumunu gösterir. Bir iş yükünün logları o iş yükünün kaynak kimliğiyle sorgulanır.

`kube` örneği aşağıdadır.

```json
{
  "cluster": "ankara-01", "namespace": "vision", "kind": "Deployment",
  "name": "face-engine", "uid": "d-01", "desired": 3, "ready": 2,
  "restarts": 9, "recentRestarts": 1, "issues": ["ReplicaUnavailable"],
  "usage": {"cpuMilli": 207, "memoryBytes": 67108864, "gpuIssue": "disabled"}
}
```

- `key` küçük harfli onaltılık SHA-256 değeridir. Girdi `cluster/namespace/kind/uid/name` UTF-8 metnidir. `kind` burada iç nesnenin `Node`, `Deployment`, `StatefulSet`, `DaemonSet`, `Pod` veya `Container` türüdür. Node için namespace boştur. Konteynerin UID’si Pod UID’sidir. Görüntü adı `cluster/namespace/kind/name` biçimindedir. Node adında namespace atlanır, konteyner adından önce Pod adı eklenir.
- `ownerKind`, `owner`, `pod` ve `node` varsa bildirilir. `restarts` ve `recentRestarts` tek konteynerde görülen en yüksek toplam ve son beş dakika artışıdır. `usage.gpuPercent` mevcutsa 0–100 aralığındadır. `metricsIssue` ve `gpuIssue` alanlarında `disabled`, `unavailable`, `forbidden`, `incomplete` ve `noPods` kullanılabilir. Eksik değerler gönderilmez.
- `PATCH /sources/{id}` için `{"tracked":true}` ile seçin. Ayrı bir istekte `{"healthEnabled":true,"kubePolicy":{"delaySeconds":60,"restartLimit":3}}` gönderin. Bekleme 0–86400 saniye, eşik 1–1000’dir. Kural değişikliği takip konumunu değiştirmez.
- `POST /agent/batch` içindeki her Kubernetes kaydı `kube` nesnesi taşır. Alanları `cluster`, `namespace` ve ilgili olduğunda `workloadKind`, `workload`, `pod`, `podUid`, `container`, `event` değerleridir. Kapsam uyuşmazlığı `400` döndürür. `GET /logs` ve `GET /logs/stream` aynı köken bilgisini verir. `events=1` yalnız olayları seçer.
- `GET /alarms?category=kubernetes` kaynak sağlık uyarılarını seçer. Log kuralları bağımsızdır. Analiz mevcut kaynak durumunu ve aynı takipteki yakın tarihli maskelenmiş olayı en fazla dört bağlam satırı içinde değerlendirir. Envanter ve kayıt erişimleri ajan grubuna bağlıdır.

## Sağlık alarmları

`GET /alarms?category=health&state=all` güncel ve geçmiş kesintileri döndürür. `category=log` yalnızca log alarmlarını listeler. Tek alarmı durumdan bağımsız izlemek için `GET /alarms?id=7&state=all` kullanın. Satırdaki `category` şu değerlerden biridir.

| Değer | Açılış ve kapanış |
|---|---|
| `agent_offline` | İlk bağlantıdan sonra 60 saniye boyunca geçerli paket alınmazsa açılır. Bir sonraki geçerli `sync` veya `batch` kapatır. Seviyesi `critical`, `kind` değeri `agent`, `sourceId` sıfır ve `source` boştur. |
| `disk_full` | Süre ve eşik koşulunu karşılayan her bağlama noktası için ayrı açılır. İlgili bölüm kapanış eşiğinin altına indiğinde `recovered` ile kapanır. Ajan ölçüm gönderirken 24 saatten uzun süre kaybolan bölüm `monitoring_stopped` ile kapanır. |
| `gpu_driver` | NVML sürüm hatası veya çalışan sürüm ile diskteki modül ya da sistem NVML sürümü arasında fark varsa açılır. Sürüm farkı saptanmayan ilk başarılı GPU ölçümü kapatır. Seviyesi `error`, `kind` değeri `agent`, `sourceId` sıfırdır. |
| `service_down` | İzlenen servisin durumu iki ardışık ölçümde `dead`, `failed`, `stopped`, `auto-restart` veya `inactive` ise açılır. `running`, `active` veya etkin birimin `exited` durumu kapatır. |
| `kubernetes` | Kaynakta her neden ayrı izlenir. `kubePolicy` bekleme süresini ve tekrar eşiğini belirler. İlk sağlıklı gözlem ilgili nedeni kapatır. |
| `container_down` | İzlenen konteyner iki ardışık ölçümde bulunamazsa ya da `exited`, `dead`, `stopped`, `restarting`, `paused`, `created` veya `removing` durumundaysa açılır. Mevcut veya eşleşen yeni konteynerin `running` durumu kapatır. |
| `log` | Log eşleşmesi, özel metin veya zaman penceresi kuralı. Önceki sürümdeki tüm alarmlar bu gruptadır. |

Bir ajanda `agent_offline`, `disk_full` ve `gpu_driver` aynı anda açık olabilir. `GET /alarms?agent=1&category=gpu_driver&state=all` sürücü geçmişini döndürür. Tekrarlanan uyuşmazlık bildirimleri aynı açık olayda kalır. Eşleşen etkin kanallara `opened` ve iyileşmede `recovered` gider. NVIDIA erişimi kapalıysa sürücü alarmı açılmaz. Erişimi kapatmak veya ajanı kaldırmak açık alarmı `monitoring_stopped` olarak sonlandırır ve bekleyen gönderimleri iptal eder.

systemd ve Docker kaynağının iki geçerli envanterde bulunmaması da kesinti sayılır. İki ölçüm arasında 60 saniye veya daha uzun süre varsa doğrulama yeniden başlar. Bilinmeyen durum iyileşme sayılmaz. `first` ilk tespiti, `last` alarmı doğrulayan ölçümü gösterir. Aynı kesintide `count` 1 kalır. `resolved` kapanış zamanıdır. `resolution` açık ve eski sürümden gelen kayıtlarda boştur. Yeni kayıtlarda `recovered` otomatik kapanış, `resolved` elle çözüm ve `monitoring_stopped` izlemenin durdurulması anlamına gelir.

`PATCH /sources/9` isteğinde `{"healthEnabled":false}` kaynak sağlığı denetimini durdurur. Varsayılan değer `true` olup yalnızca takipteki kaynaklara uygulanır. Takip veya sağlık denetimi bırakıldığında bekleyen kesinti gönderimleri iptal edilir. Log alarmları bu değişiklikten etkilenmez.

## Bildirimler

Yönetici oturumu gerekir. Parolasız demo `403` döndürür. `{kind}` yerine `telegram`, `email`, `webhook` veya adlandırılmış hedefin `id` değerini kullanın. `kind` taşıma yöntemidir. Ayar, test ve yönlendirme için hedefin `id` değerini kullanın.

| Uç | İşlem |
|---|---|
| `GET /notifications` | `channels` içinde kanal durumu, `routing` ve gizli alanları çıkarılmış ayarlar, `history` içinde son 50 gönderim bulunur. |
| `POST /notifications/targets` | `{"kind":"webhook","name":"Ankara","config":{"url":"https://example.org/alarms","enabled":false}}` gönderin. Yanıttaki `id` hedef kimliğidir. Yeni hedef, boş ve filtreli bir kapsamla başlar. |
| `PUT /notifications/{kind}` | Kanalın ayarlarını kaydeder. `enabled` otomatik gönderimi yönetir. Değiştirilen kanalın sıradaki eski bildirimleri iptal edilir. |
| `POST /notifications/{kind}/test` | Kayıtlı hedefe deneme gönderimini sıraya alır. `202` ve iş kimliği döner. Kanal başına 30 saniyede bir kullanılabilir. |
| `DELETE /notifications/{kind}` | Bağlantı ayarını siler ve bekleyen işleri iptal eder. Geçmiş saklanır. Yerleşik kanalın kuralları korunur, adlandırılmış hedefin kuralları kaldırılır. |

Telegram için `chat` ve `token`, webhook için `url`, e-posta için `host`, `port`, `mode` (`starttls` veya `tls`), `from`, `to` ve gerekirse `username` ile `password` gönderin. Anahtar, parola ve tam webhook adresi geri dönmez. Bu alanları boş göndermek kayıtlı değeri korur. SMTP hedefi, bağlantı türü veya kullanıcı değişirse parola yeniden girilir. Gönderim durumları `pending`, `sent`, `failed` ve `cancelled` değerleridir.

Webhook `Content-Type: application/json` ve `Idempotency-Key: logscope-42` örneğindeki başlıklarla gelir. Tekrar teslimleri aynı merkez için `deliveryId` ile ayırabilirsiniz.

```json
{
  "deliveryId": 42, "event": "opened", "created": 1798700001000,
  "alarmId": 7, "agent": "api-prod-01", "source": "nginx.service",
  "level": "error", "count": 10,
  "link": "https://logs.example.com:8443/#alarms?agent=1&source=9&state=all"
}
```

`event` alanı `opened`, `reminder`, `resolved` (elle), `recovered` (sessizlik süresi geçti veya çalışma durumu doğrulandı) veya `test` değerini alır. Sağlık bildirimlerinde ayrıca `category` bulunur. Disk alarmında `"disk":{"mount":"/data","percent":97}` alanı açılış veya iyileşme anındaki ölçümü taşır. Ajan bağlantı bildiriminde `source` gönderilmez. Denemede yalnızca gönderim kimliği, olay türü ve oluşturma zamanı bulunur. `link` merkez adresi tanımlandığında eklenir. Ham mesajlar bildirim gövdesine eklenmez.

### Webhook imzası

İsteğe bağlı `signingKey` en az 32 bayt olmalı. `signed` yanıtı yalnızca imza kullanıldığını gösterir. Aynı adreste boş anahtar eski değeri korur. `clearSigningKey: true` anahtarı kaldırır. Adres değiştiğinde anahtarı da yeniden tanımlayın.

İmzalı POST isteğinde `X-Logscope-Timestamp` Unix saniyesidir. Alıcı, zaman damgasını ASCII olarak alıp tek bir nokta ve ham HTTP gövdesi ile birleştirir. Bu dizinin HMAC-SHA256 değerini anahtarla hesaplar. `X-Logscope-Signature` alanıyla `sha256=` önekini ve küçük harfli hex özeti sabit süreli karşılaştırır. Gövdeyi karşılaştırmadan önce yeniden JSON’a çevirmeyin. Alıcıda zaman toleransı belirleyin ve aynı `Idempotency-Key` ile gelen tekrarları ayırın.

## Bildirim yönlendirme

Yönetici oturumu gerekir. Oturumsuz istek `401`, izleyici veya operatör `403` alır. Demo yönlendirme uçlarını sunmaz (`404`). Kanal adı `telegram`, `email` veya `webhook` olmalıdır.

| Uç | İşlem |
|---|---|
| `GET /notifications` | Her kanal için `routing` nesnesi döner. Bağlantı tanımlanmadan da okunur. İlk değer `{"version":1,"mode":"all","rules":[]}` olur. |
| `GET /notification-routing/targets` | `groups` içinde `id` ve `name`, `sources` içinde `id`, `agentId`, `kind` ve `name` döner. Yalnızca takip edilen kaynaklar listelenir. Ajanları `GET /overview` ile alın. |
| `PUT /notifications/{kind}/routing` | Kanalın tüm yönlendirme kurallarını değiştirir. Yanıtta yeni `version` ve iptal edilen gönderim sayısı `cancelled` bulunur. Bağlantı bilgilerini veya kanalın açık olma durumunu değiştirmez. |
| `POST /notification-routing/preview` | Örnek bir yeni alarmın kayıtlı yönlendirmeye göre hangi kanallarla eşleştiğini hesaplar. Gerçek gönderim, log veya alarm oluşturmaz. |

Örneğin `PUT /notifications/webhook/routing` ile 1 numaralı ajanın 12 numaralı konteynerindeki hataları ve 3 numaralı müşteri grubundaki GPU sürücüsü alarmlarını seçebilirsiniz. `version` için önce kanaldaki güncel `routing.version` değerini okuyun.

```json
{
  "version": 2,
  "mode": "filtered",
  "rules": [
    {"scope": "source", "agentId": 1, "sourceId": 12, "types": ["error", "critical", "container_down"]},
    {"scope": "group", "groupId": 3, "types": ["gpu_driver"]}
  ]
}
```

- `mode: "all"` her alarma izin verir ve `rules` boş olmalıdır. `mode: "filtered"` için 1–32 kural gerekir. En az bir eşleşme yeterlidir. Aynı kanal birden fazla kurala uysa da tek gönderim oluşturulur.
- `scope` değerleri `all` (kimlik yok), `group` (`groupId`), `agent` (`agentId`) ve `source` (`agentId` ve `sourceId`) olabilir. Aynı hedefi iki kez eklemek yerine türleri birleştirin. Grup kuralı güncel üyeliğe, doğrudan ajan ve kaynak kuralları kayıt kimliğine bağlıdır.
- `types` boş olamaz ve tekrar içeremez. Log alarmları `error`, `critical` veya `custom` ile seçilir. Sağlık alarmları ise kendi türüyle seçilir. `agent_offline`, `disk_full` ve `gpu_driver` makineye, `service_down` systemd servisine, `container_down` Docker konteynerine, `kubernetes` Kubernetes kaynağına aittir. Tek kaynak kuralı yalnızca o kaynağın log ve sağlık türlerini kabul eder.
- Geçersiz kural `400`, bilinmeyen kanal, grup veya hedef, kaldırılmış ajan, başka ajanın kaynağı veya takip edilmeyen kaynak `404` döndürür. Kanal ayarı ya da yönlendirme değiştiğinde sürüm artar. Eski sürümle kayıt `409` döndürür. Kural değişikliği `notification.routing` işlemiyle denetim günlüğüne girer.
- Kural veya grup üyeliği değişirse kapsam dışına çıkan bekleyen bildirimler, yeniden denemeler ve bakımda bekletilen iletiler iptal edilir. Başlamış bir gönderim geri alınamaz. Yeni kurallar geçmiş alarmlar için açılış üretmez. Hatırlatma ve kapanışlar yalnızca açılışın sıraya alındığı veya gönderildiği aynı hedefe gidebilir. Yönetici tarafından istenen `test` gönderimi bu filtreleri kullanmaz.

Önizleme için `{"agentId":1,"sourceId":12,"type":"critical"}` gönderin. Ajan bağlantısı veya GPU için `sourceId` değerini `0` verin veya alanı atlayın. `channels` satırlarında kanalın adı `kind`, kural eşleşmesi `matched`, bağlantı durumu `configured` ve otomatik gönderim tercihi `enabled` bulunur. Yanıttaki `locked` merkezde gönderimin kilitli olduğunu, `muted` kaynak sessizliğini, `pauseUntil` etkin bakımın bitiş zamanını belirtir. Önizleme alarmın oluştuğunu varsayar. Eşik veya log kuralını sınamak için `POST /rules/preview` kullanın.

## Planlı bakım

Yönetici oturumu gerekir. Oturumsuz istek `401`, izleyici veya operatör `403` alır. Demo bu uçları sunmaz (`404`).

| Uç | İşlem |
|---|---|
| `GET /maintenance-windows` | Merkez saati `now`, başlangıç sırasıyla etkin ve gelecek planlar `windows`, bitiş veya iptal sırasıyla en yeni 20 kayıt `history` olarak döner. |
| `POST /maintenance-windows` | Plan oluşturur. `200` yanıtında `id`, `starts` ve `ends` bulunur. |
| `DELETE /maintenance-windows/{id}` | Gelecek planı iptal eder veya etkin bakımı hemen bitirir. `200` ve `{"ok":true}` döner. Geçmişi silmez. |

Örneğin aşağıdaki gövde 1 numaralı ajanın tüm bildirimlerini bir saat bekletir.

```json
{
  "agentId": 1,
  "sourceId": 0,
  "starts": 0,
  "durationMinutes": 60,
  "note": "Sürücü güncellemesi"
}
```

- `sourceId` ve `starts` zorunludur. `sourceId: 0` tüm ajanı, GPU ve bağlantı alarmlarını da kapsar. Pozitif değer, aynı ajana ait takip edilen bir kaynağın merkezdeki kimliğidir.
- `starts: 0` hemen başlatır. İleri tarih en fazla 365 gün sonrasıdır. Başlangıç dahildir, bitiş hariçtir. `durationMinutes` 1–10080 arasında tam sayı olmalıdır. `note` isteğe bağlıdır ve tek satırda en fazla 120 karakterdir.
- Geçersiz gövde veya zaman `400`, bulunamayan hedef, kaldırılmış ajan veya takip edilmeyen kaynak `404` döndürür. Aynı hedefin çakışan planları ve bitmiş bir bakımı sonlandırma girişimi `409` döndürür. Farklı kaynaklar aynı anda bakımda olabilir. Ajan genelindeki plan o ajanın tüm kaynaklarıyla çakışır.
- Liste satırları `id`, `agentId`, `agent`, `sourceId`, `source`, `kind`, `starts`, `ends`, `note` ve `createdBy` alanlarını içerir. İptalde veya erken bitişte `stopped` gerçek işlem zamanını, `stoppedBy` işlemi yapanı gösterir. `stopped < starts` ise plan iptal edilmiştir. Ajan kaldırıldığında merkez açık ve gelecek planlarını sonlandırır. Denetim işlemleri `notification.window_create` ve `notification.window_stop` adlarıyla kaydedilir. Not, denetim günlüğüne yazılmaz.

`GET /overview` içindeki ajanlarda, `GET /agents/{id}/sources` sonuçlarında, `GET /alarms` içindeki açık alarmlarda ve `GET /notifications` içindeki bekleyen gönderimlerde `pauseUntil` etkin bakımın bitiş zamanını gösterir. Kapsam dışındaysa değer `0` olur. Ajan satırı yalnızca tüm ajanı kapsayan bakımı gösterir. Mevcut hesap ve grup kısıtları geçerlidir.

Merkez her gönderim denemesinde planı kontrol eder. Bekleme sırasında deneme hakkı kullanılmaz. Açılışı ve kapanışı aynı bakım aralığına düşen alarmın gönderimi iptal edilir. Elle istenen kanal denemeleri bakım kapsamı dışındadır.

## Yönetici tarafından SSH kurulumu

`GET /overview` yanıtındaki `installURL` alanı, sunucuda `-public-url` veya `LOGSCOPE_PUBLIC_URL` ile ayarlanmış HTTPS merkez adresidir. `demo=true` iken bu adres yalnızca yönetici ekranına geçiş için kullanılır. Aşağıdaki üç uç yönetici oturumu, doğrudan TLS bağlantısı, normal çalışma modu ve yapılandırılmış merkez adresi gerektirir.

| Yöntem ve yol | Girdi ve yanıt |
|---|---|
| `POST /installs/host-key` | `{"ip":"192.0.2.15","port":22}` gönderin. `algorithm` ve `fingerprint` döner. Bu adımda kullanıcı bilgisi gönderilmez. |
| `POST /installs` | `ip`, sayısal `port`, `username`, `password`, doğrulanmış `fingerprint` ve tercihe bağlı `docker`, `nvidia` (boolean, varsayılan `false`). NVIDIA izni yalnız ilgili aygıtlarla birlikte NVML veya `nvidia-smi` mevcutsa eklenir. `202` ile `id` ve `stage` döner. |
| `GET /installs/{id}` | Kurulum durumu, varsa `agentId`, `services`, `dockers` ve `error`. Servis ve konteyner sayısı sıfır olduğunda ilgili alan yer almayabilir. |

`POST /installs` ve tüm SSH bakım işlemlerinde `password` yerine `privateKey` (OpenSSH veya PEM içeriği, en çok 32 KiB), isteğe bağlı `passphrase` ve `sudoPassword` gönderilebilir. İki giriş yöntemini karıştırmayın. Özel anahtar yalnızca merkezde, istek belleğinde kullanılır. `sudoPassword` yalnızca sudo parola isterse kullanılır. Parmak izi sorgusuna veya `retire` işlemine kimlik bilgisi eklemeyin.

Tek IPv4 veya IPv6 adresi gönderin. SSH portu belirtilmezse 22 kullanılır. İstek gövdesi en fazla 48 KiB olabilir. SSH bilgilerini sadece onaylanan kurulumun HTTPS istek gövdesinde kullanın. İstek gövdesi kaydını ara sunucularda da kapatın.

Aşamalar `connecting`, `preparing`, `installing` ve `inventory` sırasıyla ilerler. Durumu yaklaşık saniyede bir okuyun. `ready` ilk servis envanterinin kaydedildiğini bildirir. `GET /agents/{agentId}/sources` ile kaynakları alın ve `PATCH /sources/{id}` ile seçiminizi kaydedin. `pending` durumunda ilk envanter henüz doğrulanamamıştır. Ajan kaydı korunur. `failed` durumunda `error` açıklamasını kontrol edin. Takip için kimlik bilgileri tekrar istenmez.

Kurulum kayıtları bellekte tutulur. Merkez yeniden başladığında sonuçları ajan listesinden kontrol edin. Aynı anda bir kurulum yürür. `403` kurulumun devre dışı olduğunu, `409` başka bir işin devam ettiğini, `429` dakikada toplam 12 kimlik veya kurulum isteği sınırının dolduğunu, `502` hedefin SSH anahtarının alınamadığını belirtir.

## Dosya kaynakları

Envanterde `kind=file` ve `key` olarak ajanda izinli tam yol kullanılır. Dosya takiplerinde `since` zorunludur. `filePosition` son başarılı paketteki JSON nesnesinin metin gösterimidir. Ara paketlerde gönderilmez. Merkez konumu ve zaman imlecini birlikte kaydeder. Kaynak tekrar takibe alındığında eski konum kullanılmaz. Okuma yetkisi yalnızca ajanın [yerel izin listesiyle](ISLETIM.md#dosya-takibi) verilir.

## Ajan yönetimi

`GET /agent-releases` yalnızca yöneticiye açık etkin ajanların `agents` listesini döndürür. Her satır `id`, `name`, `arch`, `build`, `bundle` ve onaylanmış `ip`, `port`, `fingerprint` bilgilerini taşır. Sıralı `update` isteği `expectedBuild` ve `expectedBundle` değerlerini birlikte gönderir. Sürüm veya SSH hedefi önizlemeden sonra değiştiyse `409` döner.

`GET /agents/{id}/maintenance` yanıtındaki `ip`, `port` ve `fingerprint` alanları yönetici tarafından doğrulanan SSH hedefini gösterir. Eski bir ajan IP adıyla kayıtlıysa ilk hedef bu addır. Adres yoksa boş döner. Envanter IP'si SSH adresini değiştiremez. `arch` mimari, `build` çalışan dosyanın SHA-256 özeti, `bundle` merkezdeki aynı mimariye ait paketin özetidir. Bilinmeyen değerler boş metindir. `synced` son envanter, `removedAt` takibin sonlandırıldığı zamandır. Sıfır henüz gerçekleşmediğini gösterir.

`POST /agents/{id}/maintenance` için normal modda HTTPS yönetici oturumu ve `confirm: true` gerekir. Gövde sınırı 48 KiB'tır. SSH işlemlerinde önce `POST /installs/host-key` ile parmak izini alıp doğrulayın. Kullanıcı adı ve SSH bilgileri yalnızca onay adımında gönderilir. Kurulumla aynı anda ikinci bir işlem yapılamaz. SSH kimlik sorgusu, kurulum ve SSH bakım istekleri dakikada 12 istek sınırını paylaşır.

| `action` | Diğer alanlar | Sonuç |
|---|---|---|
| `update`, `repair` | `ip`, `port` (varsayılan 22), `username`, `password`, `fingerprint` | `202` ile `id`, `agentId`, `stage`. Yeni süreçten beklenen sürüm ve en az bir servis beklenir. |
| `nvidia_on`, `nvidia_off` | Aynı SSH alanları | `202`. NVIDIA aygıtlarını gösterir veya gizler. Aygıtların erişilebilir olması başarılı ölçüm garantisi vermez. |
| `docker_on`, `docker_off` | Aynı SSH alanları. `docker_on` ayrıca ajan adına eşit `confirmName` ister. | `202`. Docker grubu ve keşif ayarı birlikte değiştirilir. Kapalıyken kayıtlı takipler duraklar. |
| `kube_on` | Aynı SSH alanları, ajan adına eşit `confirmName` ve tek `namespace` (örneğin `vision`) | `202`. Güncel ajanda seçilen namespace için salt okunur erişim oluşturur. Takip açmaz. |
| `kube_off` | Aynı SSH alanları. `namespace` gönderilmez. | `202`. Hedefi merkezde kayıtlı namespace belirler. Panelin kurduğu erişimi kapatır. |
| `rotate` | Aynı SSH alanları ve ajan adına eşit `confirmName` | `202`. Yeni anahtar makineye yazılır. Yanıtta anahtar bulunmaz. |
| `remove` | Aynı SSH alanları ve ajan adına birebir eşit `confirmName` | `202` döner. Makinede kaldırma doğrulandıktan sonra merkez kaydı kapatılır. |
| `retire` | Yalnızca `confirmName` ve onay. Örnek gövde `{"action":"retire","confirm":true,"confirmName":"eski-makine"}` | `200` döner. SSH bilgisi kabul edilmez. Son bir dakikada bağlantı varsa işlem reddedilir. |

`GET /agents/{id}/maintenance` içindeki `docker` ve `nvidia` son bilinen erişim durumlarıdır. Değerler `true`, `false` veya henüz bilinmiyorsa `null` olabilir. `GET /overview` içindeki `dockerEnabled=false` durumunda duraklatılmış konteynerler erişim hatası veya yeni kesinti alarmı üretmez.

`kubeNamespace` varsa panelden yönetilen namespace’i, `kubeReported` son envanterde küme bildirimi olup olmadığını gösterir. Elle yapılandırılmış küme panelden değiştirilmez. `kube_on` için `namespace` 1–63 küçük ASCII harfi, rakam ve tireden oluşur. Başta ve sonda tire, liste, joker ve dosya yolu kabul edilmez. Sunucu adresi, kubeconfig veya Kubernetes belirteci bu istekte yer almaz.

`kube_on` için `ready` koşulu, yeni ajan sürecinden servislerle birlikte `kube-<ajan kimliği>` kümesinin yalnızca istenen namespace’i ve hatasız envanteri bildirmesidir. Boş namespace geçerlidir. `kube_off` sonrasında yeni süreç yalnızca makine envanteri göndermelidir. Panelde yönetilen erişim kapatılmadan `remove` isteği `409` döndürür. Çevrimdışı `retire` yalnızca merkezi etkiler ve küme izinlerini kaldırmaz.

`jobs` dizisi en yeni işlemle başlar. Başlatılan işlemi `id` ile eşleştirin. Her kayıt `action`, `stage`, `started`, `finished` ve varsa `error` taşır. `finished=0` işlemin sürdüğünü belirtir. Aşamalar `connecting`, `applying` ve envanter bekleyen işlemler için `inventory` olabilir. Son durumlar `ready` (doğrulandı), `failed` (başarısız), `pending` (sonuç doğrulanamadı) ve `interrupted` (merkez yeniden başladı) şeklindedir. Belirsiz sonuçta otomatik tekrar yapılmaz.

SSH ile `rotate` sırasında eski anahtar, yeni anahtarla ilk servis envanteri kaydedilene kadar çalışır. Yeni anahtar 10 dakika içinde yalnızca `inventory`, `pending` veya `interrupted` aşamasında `POST /agent/sync` ile etkinleşebilir. Log ve ölçüm istekleri anahtarı etkinleştiremez. Başarısız kurulumda eski anahtar korunur. Ayrı `POST /agents/{id}/rotate` ucu elle yenileme içindir ve önceki anahtarı hemen iptal eder.

SSH işlemleri için merkez adresi gerekir. Eksik onay veya geçersiz alanlar `400`, kapalı işlem `403`, yanlış IP, değişen parmak izi veya çakışan işlem `409`, hız sınırı `429` döndürür. Kaldırılan veya bakımı süren kayıtta anahtar yenileme kapalıdır. `GET /overview` içindeki `removedAt>0` kayıtları çevrimdışı arşiv kayıtlarıdır. Adın sonuna kayıt numarası eklenir. Aynı adla yeniden kurulum yeni bir kimlik alır. Önceki loglar ve alarmlar eski kimlik üzerinden sorgulanabilir.

## Ajan protokolü

Ajanlar aşağıdaki üç uca `Authorization: Bearer <ajan anahtarı>` ile bağlanır. Anahtarlar sunucuda özet olarak tutulur. Anahtarı sorgu dizgesine yazmayın.

### POST /agent/metrics

Ölçümler log aktarımından bağımsız gönderilir. Ajan numarası anahtardan, zaman merkez saatinden alınır. İstek gövdesinde `agentId` ve `at` bulunmaz. Örnek paket aşağıdadır.

```json
{
  "cpuPercent": 21.5,
  "memory": {"used": 4294967296, "total": 17179869184},
  "disks": [{"mount": "/", "used": 32212254720, "total": 107374182400, "available": 73014444032}],
  "gpuStatus": "ok",
  "gpuDriver": {"running": "580.196.07", "installed": "580.196.07", "library": "580.196.07", "reader": "nvml"},
  "gpus": [
    {"index": 0, "name": "NVIDIA RTX A4000", "percent": 0, "temperature": 44,
     "memory": {"used": 2147483648, "total": 17179869184}}
  ]
}
```

- Boyutlar bayt, sıcaklık °C, kullanım değerleri 0–100 arasındadır. Okunamayan CPU, RAM, kart kullanımı, sıcaklık veya kart belleği `null` olabilir. Sıfır geçerli bir ölçümdür.
- `gpuStatus` kartlar okunabiliyorsa `ok`, araç yoksa `unsupported`, aygıt erişimi veya sorgu başarısızsa `unavailable` olur. Son iki durumda `gpus` boştur.
- İsteğe bağlı `gpuReason` alanı `unsupported` için `smi_missing`, `unavailable` için `device_hidden`, `permission_denied`, `version_mismatch`, `driver_unavailable`, `timeout`, `no_device`, `invalid_output` veya `query_failed` olabilir. Başarılı sorguda gönderilmez. Ham sürücü çıktısı kabul edilmez.
- Faz 12.2 ajanının isteğe bağlı `gpuDriver` nesnesi çalışan modülü (`running`), `modinfo` ile okunan kurulu modülü (`installed`), sistemdeki NVML dosyasının sürümünü (`library`) ve ölçüm yöntemini (`reader`, `nvml` veya `nvidia-smi`) taşır. Sürümler noktayla ayrılmış 2–4 sayıdan oluşur, her sayı en fazla altı basamaklıdır. Bilinmeyen değerleri atlayın. Önce merkezi güncelleyin.
- `gpuMaintenance` yalnızca merkez tarafından hesaplanır. `gpuReason=version_mismatch` veya `running` ile bilinen `installed` ya da `library` arasında fark varsa ölçüm yanıtına `true` olarak eklenir. Geçici kütüphane kullanan bir ajan aynı anda `gpuStatus=ok` ve bakım uyarısı gösterebilir. Eksik bir sürüm tek başına uyumsuzluk sayılmaz.
- En az bir ölçüm gerekir. Gövde en fazla 64 KiB, liste başına sınır 32 aygıttır. Yinelenen bağlama noktaları ve GPU numaraları, kapasiteyi aşan değerler ve bilinmeyen alanlar reddedilir.
- Başarılı istekte `{"ok":true}` döner. Her dakika aynı ajanın önceki örneği yenilenir. Yeni kayıt geldiğinde 24 saatlik pencerenin öncesindeki dakika kayıtları temizlenir. GPU alarmı ve bildirim kuyruğu ölçümle aynı işlemde güncellenir. Ölçüm paketi envanter bağlantı zamanını yenilemez, bağlantı ve kaynak alarmlarını etkilemez.

### POST /agent/sync

`X-Logscope-Access` başlığındaki iki boolean değer sırasıyla Docker keşfinin açık olduğunu ve ajanın `/dev/nvidiactl` aygıtını gördüğünü belirtir. Örneğin `true,false` Docker keşfi açıkken NVIDIA aygıtının görünmediğini bildirir. Bu başlık makineye izin vermez. Önce merkezi güncelleyin.

Faz 13 ajanı isteğe bağlı `X-Logscope-Build` başlığını gönderir. Biçim `mimari:sha256:süreç-kimliği` şeklindedir. Mimari `amd64` veya `arm64` olabilir. Özet 64 küçük onaltılık karakterdir. Son alan her süreçte yeniden üretilir. Bu başlık kimlik doğrulaması için kullanılmaz. Başlık göndermeyen eski ajanlar izlenmeye devam eder.

Ajan makine bilgisini ve tam envanteri gönderir. `service` anahtarı gerçek birim adı, `docker` anahtarı konteynerin 64 haneli kimliğidir. `errors` alanında birim veya konteyner için son turdaki okuma hatası bildirilebilir.

Docker kaynağında isteğe bağlı `compose` nesnesi `com.docker.compose.project`, `com.docker.compose.service` ve `com.docker.compose.oneoff` etiketlerinden üretilir. `oneOff` yoksa `false` kabul edilir. Aynı tür ve anahtar iki kez bildirilemez. Eksik envanterde `issue` doldurulur ve otomatik geçiş yapılmaz. Yeni ajanı devreye almadan önce merkezi güncelleyin.

```json
{
  "host": "api-prod-01",
  "ip": "10.20.0.11",
  "issue": "",
  "sources": [
    {"kind":"service","key":"nginx.service","name":"nginx.service","detail":"HTTP server","state":"running"},
    {"kind":"docker","key":"b38b1ae0f3881712daff86fd2953739deb0965e6b4ec98d339b56502e9fb27ca","name":"api-gateway","detail":"gateway:2.8","state":"running","compose":{"project":"gateway","service":"api","oneOff":false}}
  ],
  "errors": {}
}
```

Kuyruksuz ajan yalnızca o an envanterde bulunan takipleri alır. Seçili kaynak yoksa yanıt `[]` olur. Faz 19 ajanı kuyruk açıkken istek gövdesine aşağıdaki gibi bir `queue` alanı ekler.

```json
{"queue":{"batches":3,"events":502,"bytes":47812,"limit":134217728,"oldest":1798700001000,"full":false,"pendingDocker":[8]}}
```

`bytes` şifreli paketlerin toplam boyutudur. `limit` bayt cinsinden kotadır. Sıradaki paket sığmadığında `full` değeri `true` olabilir. `oldest` ilk paketin yerel diske yazıldığı zamanı, paket yoksa `0` değerini taşır. `pendingDocker` kuyrukta paketi olan Docker takiplerinin kaynak numaralarını içerir. Önceki kimliğin paketleri bitene kadar otomatik eşleşme bekler. `GET /overview` içindeki `agents[].queue` bu listeyi içermez. Merkez son rapor zamanını `reportedAt` olarak ekler. Eski veya kuyruksuz ajanlarda `queue` değeri `null` olur.

Kuyruk kullanan ajana envanterden düşmüş kaynaklar dahil tüm etkin takipler döner. Ajan eksik kaynaklar için yalnızca önceden kaydettiği paketleri gönderebilir. `from` merkezin onayladığı konumdur. `since` takibin başladığı anı belirtir ve takip yeniden açıldığında değişir.

```json
[{"id":7,"kind":"service","key":"nginx.service","from":1798700000000,"since":1798699999000}]
```

### POST /agent/batch

Her istek yalnızca tek kaynağa aittir. `from` merkezin güncel konumuyla eşleşmelidir. Kuyruklu ajan her pakette `since` gönderir. Takip durdurulduysa, `since` değiştiyse veya kuyruklu Docker paketi doğru `dockerKey` değerini taşımıyorsa yanıt `409` olur. `since` göndermeyen eski ajanlar yalnızca envanterdeki kaynaklara yazabilir. Örnekteki zamanları mevcut okuma konumuna göre değiştirin.

Yeni ajan Docker paketlerinde `dockerKey` alanına eşitlemede alınan tam `key` değerini yazar. Yanlış veya eski kimlikte merkez paketi yazmadan `409` döndürür. Bu alanı göndermeyen eski ajanlar desteklenir. Konteyner değişince aynı `uid` yeni konteynerde yeniden kullanılabilir. Aynı konteynerin tekrarlanan paketleri tek kez işlenir.

```json
{
  "sourceId": 7,
  "since": 1798699999000,
  "from": 1798700000000,
  "to": 1798700005000,
  "partial": false,
  "events": [
    {"uid":"source-event-101","at":1798700001000,"level":"info","message":"Started"},
    {"uid":"source-event-102","at":1798700002500,"level":"error","message":"Connection refused"}
  ]
}
```

`sync` için isteğe bağlı `X-Logscope-Time` başlığı ajanın Unix zamanını milisaniye olarak taşır. `queue.rejected` ve `queue.rejectedSource` yerelde ayrılan kayıt sayısı ve son kaynağıdır. `batch` 400 yanıtında `X-Logscope-Reject` değeri `clock`, `window` veya `event` olabilir. Son durumda `X-Logscope-Index` sıfır tabanlı kayıt sırasıdır.

Kayıt kimliği aynı kaynak için benzersiz olmalıdır. Büyük aktarımlarda aynı aralığı `partial=true` ile parçalar halinde gönderin. Son pakette `partial=false` olunca okuma konumu `to` değerine taşınır. Boş son paket geçerlidir. Paket üst sınırı 8 MiB, 2.000 olay ve bir saatlik aralıktır. Ajan gönderirken daha küçük parçalara ayırır.

`400` geçersiz veri, `401` eksik veya geçersiz kimlik, `404` bulunamayan nesne, `409` ad çakışması veya geçersiz takip konumu, `415` hatalı içerik türü, `429` çok sayıda başarısız giriş anlamına gelir. Ajan `409` döndüğünde envanteri eşitleyip yeni okuma konumunu kullanır.

### Kubernetes ölçüm kaynağı

`kube.usage.local=true` CPU ve belleğin yerel cgroup v2 sayaçlarından geldiğini belirtir. `processGPU=true` verisi, eşleşen işlemler arasındaki en yüksek SM kullanımını gösterir. `metricsIssue=warming` ikinci CPU örneğinin beklendiğini, `gpuIssue=noProcess` ölçülebilen bir GPU işlemi olmadığını belirtir. Eksik sayılar sıfır olarak yorumlanmamalıdır.
