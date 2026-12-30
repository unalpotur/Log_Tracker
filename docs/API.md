# Logscope API v1

Temel yol `/api/v1`. Yanıtlar JSON biçimindedir. İstek gövdelerinde `Content-Type: application/json` kullanın. Zamanlar UTC tabanlı Unix milisaniyesidir. Web paneli bunları tarayıcının yerel saatine çevirir.

## Yönetici oturumu

`POST /login` için `{"password":"…"}` gönderin. Başarılı giriş sekiz saat geçerli, HttpOnly ve SameSite=Strict bir oturum çerezi döndürür. HTTPS bağlantısında Secure kullanılır. Sunucu yeniden başlayınca oturumlar sona erer. `POST /logout` oturumu iptal eder. `GET /healthz` API öneki olmadan ve çerez gerektirmeden veritabanı bağlantısını kontrol eder.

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

| Yöntem ve yol | İşlev |
|---|---|
| `GET /overview?hours=24` | Ajanlar, açık alarm sayısı, en son güncellenen dört açık alarm ve 96 zaman dilimi. `hours` için 1, 6, 24 veya 168. |
| `POST /agents` | `{"name":"api-prod-01"}` ile bekleyen ajan oluşturur. Dönen `id` ve `token` alanlarından anahtar sadece bu yanıtta görülür. |
| `POST /agents/{id}/rotate` | Yeni anahtar üretir ve eskisini geçersiz kılar. |
| `GET /agents/{id}/sources` | Envanter, takip durumu, hata, okuma konumu ve ek kural. `present=false` son envanterde bulunmayan kaynaktır. |
| `PATCH /sources/{id}` | `{"tracked":true}` başlatır, `{"tracked":false}` bırakır. `{"rule":"timeout"}` ek kuralı ayarlar, boş metin kaldırır. İstek başına tek ayar. |
| `GET /logs` | `agent`, `source`, `level`, `q`, `from`, `to`, `before` filtreleri. Seviyeler `info`, `warning`, `error`, `critical`. |
| `GET /alarms` | `agent`, `source`, `state`, `q`, `before` filtreleri. `state` değerleri `open` (varsayılan), `closed` ve `all`. Kural alarmlarının seviyesi `custom`. |
| `POST /alarms/{id}/resolve` | Açık alarmı çözüldü olarak işaretler. Logları silmez. |

`agent` ve `source` sayısal kimliklerdir. `from` dahil, `to` hariçtir. `q` mesajda geçen metni arar. SQLite'ın yerleşik `lower` işlevi ASCII harflerde büyük ve küçük harf ayrımını kaldırır. Türkçe karakterlerde yazım biçimini koruyun.

Log ve alarm listeleri son eklenen kayıttan başlayarak en çok 100 satır döndürür. `{"rows":[...],"more":true}` alırsanız son satırın `id` değerini `before` parametresine geçin. Zaman grafiği ve son alarmlar kayıt zamanına göre hesaplanır. Gecikmiş aktarımlarda arşive ekleme sırası farklı olabilir.

## Yönetici tarafından SSH kurulumu

`GET /overview` yanıtındaki `installURL` alanı, sunucuda `-public-url` veya `LOGSCOPE_PUBLIC_URL` ile ayarlanmış HTTPS merkez adresidir. `demo=true` iken bu adres yalnızca yönetici ekranına geçiş için kullanılır. Aşağıdaki üç uç yönetici oturumu, doğrudan TLS bağlantısı, normal çalışma modu ve yapılandırılmış merkez adresi gerektirir.

| Yöntem ve yol | Girdi ve yanıt |
|---|---|
| `POST /installs/host-key` | `{"ip":"192.0.2.15","port":22}` gönderin. `algorithm` ve `fingerprint` döner. Bu adımda kullanıcı bilgisi gönderilmez. |
| `POST /installs` | `ip`, sayısal `port`, `username`, `password`, doğrulanmış `fingerprint` ve tercihe bağlı `docker` (boolean, varsayılan `false`). `202` ile `id` ve `stage` döner. |
| `GET /installs/{id}` | Kurulum durumu, varsa `agentId`, `services`, `dockers` ve `error`. Servis ve konteyner sayısı sıfır olduğunda ilgili alan yer almayabilir. |

Tek IPv4 veya IPv6 adresi gönderin. SSH portu belirtilmezse 22 kullanılır. İstek gövdesi en fazla 8 KiB olabilir. SSH parolasını sadece onaylanan kurulumun HTTPS istek gövdesinde kullanın. İstek gövdesi kaydını ara sunucularda da kapatın.

Aşamalar `connecting`, `preparing`, `installing` ve `inventory` sırasıyla ilerler. Durumu yaklaşık saniyede bir okuyun. `ready` ilk servis envanterinin kaydedildiğini bildirir. `GET /agents/{agentId}/sources` ile kaynakları alın ve `PATCH /sources/{id}` ile seçiminizi kaydedin. `pending` durumunda ilk envanter henüz doğrulanamamıştır. Ajan kaydı korunur. `failed` durumunda `error` açıklamasını kontrol edin. Takip için kimlik bilgileri tekrar istenmez.

Kurulum kayıtları bellekte tutulur. Merkez yeniden başladığında sonuçları ajan listesinden kontrol edin. Aynı anda bir kurulum yürür. `403` kurulumun devre dışı olduğunu, `409` başka bir işin devam ettiğini, `429` dakikada toplam 12 kimlik veya kurulum isteği sınırının dolduğunu, `502` hedefin SSH anahtarının alınamadığını belirtir.

## Ajan protokolü

Ajanlar yalnızca aşağıdaki iki uca `Authorization: Bearer <ajan anahtarı>` ile bağlanır. Anahtarlar sunucuda özet olarak tutulur. Anahtarı sorgu dizgesine yazmayın.

### POST /agent/sync

Ajan makine bilgisini ve tam envanteri gönderir. `service` anahtarı gerçek birim adı, `docker` anahtarı konteynerin 64 haneli kimliğidir. `errors` alanında birim veya konteyner için son turdaki okuma hatası bildirilebilir.

```json
{
  "host": "api-prod-01",
  "ip": "10.20.0.11",
  "issue": "",
  "sources": [
    {"kind":"service","key":"nginx.service","name":"nginx.service","detail":"HTTP server","state":"running"}
  ],
  "errors": {}
}
```

Yanıt izlenmesi gereken ve son envanterde bulunan kaynaklardan oluşur. Henüz bir kaynak seçilmediyse `[]` döner. Örnek bir seçim şu biçimdedir.

```json
[{"id":7,"kind":"service","key":"nginx.service","from":1798700000000}]
```

### POST /agent/batch

Her istek yalnızca tek kaynağa aittir. `from` eşitleme yanıtındaki değeri taşımalıdır. Örnekteki zamanları mevcut okuma konumuna göre değiştirin.

```json
{
  "sourceId": 7,
  "from": 1798700000000,
  "to": 1798700005000,
  "partial": false,
  "events": [
    {"uid":"source-event-101","at":1798700001000,"level":"info","message":"Started"},
    {"uid":"source-event-102","at":1798700002500,"level":"error","message":"Connection refused"}
  ]
}
```

Kayıt kimliği aynı kaynak için benzersiz olmalıdır. Büyük aktarımlarda aynı aralığı `partial=true` ile parçalar halinde gönderin. Son pakette `partial=false` olunca okuma konumu `to` değerine taşınır. Boş son paket geçerlidir. Paket üst sınırı 8 MiB, 2.000 olay ve bir saatlik aralıktır. Ajan gönderirken daha küçük parçalara ayırır.

`400` geçersiz veri, `401` eksik veya geçersiz kimlik, `404` bulunamayan nesne, `409` ad çakışması veya geçersiz takip konumu, `415` hatalı içerik türü, `429` çok sayıda başarısız giriş anlamına gelir. Ajan `409` döndüğünde envanteri eşitleyip yeni okuma konumunu kullanır.
