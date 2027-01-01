# Kubernetes takibi

**Ajanlar → makine → Kubernetes** sekmesinde önce **Pod’lar** görünür. Namespace başlığında hazır ve tamamlanmış Pod’ların sayısı bulunur. Başlığa tıklayarak grubu kapatıp açın. Birden çok namespace varsa seçim listesinden tek birine geçebilirsiniz. İzin verilen boş namespace’ler de bu listede görünür.

Pod satırının solundaki oku açarak konteynerlerini inceleyin. Bir konteyner adını ararsanız ilgili Pod açılır. Kaynak adına tıklayarak kimliğini, son ölçümlerini, hazır sayısını ve olay bağlantısını inceleyin. **İş yükleri**, **Konteynerler** ve **Tüm türler** aynı envanteri farklı düzeylerde listeler.

![İki namespace içinde aynı isimli Pod’lar ve vision grubunda açılmış konteyner](kubernetes.png)

## Loglar nerede?

Pod listesi, Kubernetes API’den okunabilen kaynakları gösterir. **Takip dışı** görünen kaynak için merkez yeni log toplamaz. **Takip et** seçildikten sonra ilk uygulama satırı gelene kadar **Log bekleniyor** görünür. Seçimden önce üretilmiş loglar geriye dönük alınmaz.

**Son log** sütunundaki zaman arşivdeki son uygulama satırına götürür. Kubernetes olayları ve boş okumalar bu zamanı değiştirmez. Bir Pod için **Deployment logları** görünüyorsa bu bağlantı, o iş yükünün tüm replikalarının ortak arşivini açar. Zaman da iş yüküne aittir. Pod’u ikinci kez takibe almak aynı satırın iki ayrı kaynağa yazılmasına yol açabilir.

## Takip biçimi

| Seçim | Hangi kayıtlar gelir? |
|---|---|
| Deployment | Deployment UID’sine bağlı ReplicaSet’lerin yönettiği Pod’ların tüm konteynerleri |
| StatefulSet veya DaemonSet | İlgili denetleyici UID’sinin yönettiği Pod’lar ve konteynerleri |
| Pod | Yalnızca seçilen Pod UID’sinin konteynerleri |
| Konteyner | Aynı Pod UID’si içinde bu adı taşıyan konteyner |
| Node | Düğümün hazır olma durumu ve erişim verilen namespace’lerdeki düğüm olayları |

Örneğin `face-engine` güncellendiğinde veya ölçeklendiğinde yeni Pod’lara geçmek için **İş yükleri → Deployment → face-engine → Takip et** seçin. Bir replikayı incelemek için **Pod’lar** düğmesini kullanın. Yeni bir Deployment aynı adla baştan kurulursa UID değişir. Eski takip o kaynağa geçmez. Sahiplik [Kubernetes ownerReferences](https://kubernetes.io/docs/concepts/overview/working-with-objects/owners-dependents/) üzerinden doğrulanır.

Takip başladıktan sonraki log ve ilgili Events kayıtları aynı arşiv ve canlı akışta görünür. Yalnız olayları görmek için **Kayıt türü → Kubernetes olayları** seçin. Üst iş yükünü ve altındaki Pod’u ayrı ayrı seçmek iki bağımsız takip oluşturur. Aynı satır her takipte bir kez yer alabilir. **Takibi bırak** kümede değişiklik yapmaz.

## Erişim sınırı ve yükseltme

Önce merkezi ve bildirim anahtarını yedekleyin, ardından merkezi güncelleyin. Faz 19 kayıtları ilk açılışta taşınır. Kubernetes’i okuyacak Linux ajanını güncelleyin ve yerel kuyruğun etkin olduğunu doğrulayın. Sistemde önceden kurulu ajanlar kendi Docker ve systemd seçimleriyle çalışmayı sürdürür.

Bir ajan kimliği tek bir küme adı ve izin kümesi kullanır. Birden fazla küme veya birbirinden ayrı müşteri grupları için ayrı ajan kimlikleri ve kuyruk dizinleri kullanın. Birden fazla ajan aynı kümeyi görüyorsa takibi tek ajanda açın. Kullanıcıların erişim sınırı ajan grubudur. Namespace filtresi yalnızca görünümü daraltır. Mevcut ajana erişim vermeden önce grup üyeliğini kontrol edin.

## Panelden erişim

HTTPS panelinde yönetici oturumu kullanın. Bu seçenek, ajan ile yerel kubeadm kontrol düzleminin aynı Linux makinesinde çalışması içindir. Standart systemd ajanı, yerel kuyruk, Python 3.8 veya üzeri, [`kubectl create token`](https://kubernetes.io/docs/reference/kubectl/generated/kubectl_create/kubectl_create_token/) destekli kubectl ve yalnızca root tarafından okunabilen `/etc/kubernetes/admin.conf` gerekir. Hedefte root veya aynı parolayla sudo kullanabilen SSH hesabı gerekir.

1. **Ajanlar → makine → Ajanı yönet** ekranını açın. **Önce ajanı güncelleyin** yazıyorsa **Ajanı güncelle** işlemini tamamlayın.
2. **Kubernetes → Aç** seçin. Mevcut bir namespace adı girin (örneğin `vision`). SSH bilgilerini girip **SSH kimliğini al** seçin.
3. Parmak izini hedef makineninkiyle karşılaştırın. Namespace’i kontrol edin, ajan adını aynen yazın ve **Kubernetes erişimini aç** ile onaylayın.
4. **Tamamlandı** ve **Erişim açık** göründüğünde **Kubernetes → Pod’lar** filtresini seçin. Kubernetes sekmesindeki toplam, Pod’larla birlikte iş yüklerini ve konteynerleri de kapsar. Kaynakları görmek log toplamayı başlatmaz. Bunun için ilgili satırda **Takip et** seçin.

Her ajan için seçilen namespace’te yeni bir ServiceAccount, Role ve [RoleBinding](https://kubernetes.io/docs/reference/access-authn-authz/rbac/#rolebinding-and-clusterrolebinding) oluşturulur. İzinler Pod ve log okuma, iş yükü, olay ve varsa Pod ölçümlerini listelemeyle sınırlıdır. Node erişimi açılmaz. İzin kontrolü Secret okuma veya Pod içinde komut çalıştırma yetkisi saptarsa kurulum durur. Ajan yeniden başlar. Kubernetes iş yükleri ve diğer takip seçimleri korunur.

Yönetici ayarı hedef makinede kalır. Ajan, `/etc/logscope-kube-managed/kubernetes.json` dosyasını ve `/run/logscope-kube-managed/token` altındaki kısa ömürlü belirteci kullanır. `logscope-kube-token.timer` açılışta ve ardından yaklaşık 10 dakikada bir yenileme hizmetini çalıştırır. Hizmet bir saatlik belirteç ister, gerçek süreyi küme belirler. Yenileme ajanı yeniden başlatmaz. Sorun halinde hedefte `systemctl status logscope-kube-token.timer logscope-kube-token.service` ile durumu kontrol edin. Parola, belirteç veya yönetici dosyasını paylaşmayın.

**Kapatmak için** aynı ekranda **Kubernetes → Kapat** seçin ve SSH kimliğini doğrulayın. Logscope, kendi systemd ayarlarını ve kimlikleri kayıtla eşleşen Kubernetes nesnelerini kaldırır. Arşiv korunur. Namespace değiştirmeden veya ajanı kaldırmadan önce bu adımı tamamlayın. **Yalnızca merkezden çıkar** uzak makineye bağlanmadığı için izinleri ve yenilemeyi açık bırakır. **Elle yapılandırıldı** durumundaki bağlantılar panelden değiştirilmez.

SSH bağlantısı işlem sırasında kesilirse **Doğrulanamadı** durumunu kontrol edin. **Erişim açık** görünene kadar son envanteri ve hedefteki yenileme hizmetini denetleyin. Bağlantı elle yapılandırılmış görünüyor ve hedefte `/etc/logscope-kube-managed` bulunuyorsa, yeniden kurmadan önce makinedeki yönetilen erişimi ve merkezdeki işlem geçmişini karşılaştırın. Mevcut kaynaklar otomatik olarak devralınmaz.

## Elle kurulum

Ayrı makinedeki küme, birden fazla namespace veya Node erişimi için bu yolu kullanın. Panelden bağladığınız ajanda aşağıdaki kurulumu ayrıca çalıştırmayın.

### 1. Salt okunur Kubernetes hesabı

Mevcut bir namespace seçin. Aşağıdaki örnek bu namespace içinde yeni bir ServiceAccount, Role ve RoleBinding oluşturur. Önce seçilen bağlamı ve dosyayı inceleyin. Nesneler zaten varsa sahipliğini doğrulamadan değiştirmeyin.

```bash
kubectl config current-context
NS=vision
kubectl get namespace "$NS"
sed "s/logscope-example/$NS/g" docs/kubernetes-rbac.yaml | kubectl create -f -
kubectl auth can-i list pods --as="system:serviceaccount:$NS:logscope-reader" -n "$NS"
kubectl auth can-i get pods/log --as="system:serviceaccount:$NS:logscope-reader" -n "$NS"
kubectl auth can-i get secrets --as="system:serviceaccount:$NS:logscope-reader" -n "$NS"
```

İlk iki izin için `yes`, Secret erişimi için `no` beklenir. Örnek hesap Pod okuma, log alma ve izin verilen envanter, olay ve Pod ölçümlerini listeleme yetkilerine sahiptir. Exec, port yönlendirme, Secret okuma veya yazma izni istemez. Pod loglarında hassas içerik bulunabileceğini dikkate alın. Ek namespace’ler için Role ve RoleBinding bölümünü o namespace’e uygulayın, `subjects[].namespace` ilk ServiceAccount’ın bulunduğu namespace olarak kalsın. [Kubernetes RBAC](https://kubernetes.io/docs/reference/access-authn-authz/rbac/) izinleri birikimlidir.

### 2. Ajan yapılandırması

Standart kurulumda `/etc/logscope` yalnızca root tarafından okunur. Ajanın okuyacağı küme yapılandırması ve açık CA için ayrı bir dizin oluşturun.

```bash
sudo install -d -m 0750 -o root -g logscope-agent /etc/logscope-kubernetes
sudo install -o root -g logscope-agent -m 0640 kube-ca.crt kubernetes.json /etc/logscope-kubernetes/
```

`/etc/logscope-kubernetes/kubernetes.json` örneği aşağıdadır. `server` için ajan makinesinden erişilen ve API sertifikasında yer alan gerçek HTTPS adresini kullanın. `caFile` Kubernetes API sunucusunun açık CA sertifikasıdır. Ajanın merkeze bağlantı sertifikası ayrı tutulur. Ajan dizininin mevcut izinlerini değiştirmeyin.

```json
{
  "cluster": "ankara-01",
  "server": "https://192.0.2.10:6443",
  "caFile": "/etc/logscope-kubernetes/kube-ca.crt",
  "tokenFile": "/run/logscope-kubernetes/token",
  "namespaces": ["vision"],
  "nodes": false,
  "clusterOnly": false
}
```

`cluster` kısa ve kalıcı bir addır. `namespaces` boş olamaz. `clusterOnly: false` mevcut Docker ve systemd envanterini sürdürür. `true` yalnızca kümeye ayrılmış yeni bir ajanda kullanılmalıdır. Ajan `-kube-config` veya `LOGSCOPE_KUBE_CONFIG` ile dosyayı alır. Kuyruk için `-queue-dir` ya da `LOGSCOPE_QUEUE_DIR` gerekir.

Küme içinde çalışıyorsanız ajan Pod’una [kısa ömürlü ServiceAccount token’ını](https://kubernetes.io/docs/concepts/security/service-accounts/) yansıtın. Ajan her istekte dosyayı yeniden okur. Sistem hizmeti kullanıyorsanız token dosyasını süresi dolmadan yenileyen güvenilir bir mekanizma kurun. Aşağıdaki komutlar, yönetici bağlamı olan bir makinedeki kısa pilot içindir. Üretimde yenilemeyi zamanlayın. [Token süresini API sunucusu belirler](https://kubernetes.io/docs/reference/kubectl/generated/kubectl_create/kubectl_create_token/).

```bash
set -euo pipefail
NS=vision
sudo install -d -m 0750 -o root -g logscope-agent /run/logscope-kubernetes
kubectl -n "$NS" create token logscope-reader --duration=1h |
  sudo install -o root -g logscope-agent -m 0640 /dev/stdin /run/logscope-kubernetes/token.new
sudo mv /run/logscope-kubernetes/token.new /run/logscope-kubernetes/token
sudo -u logscope-agent test -r /etc/logscope-kubernetes/kube-ca.crt
sudo -u logscope-agent test -r /etc/logscope-kubernetes/kubernetes.json
sudo -u logscope-agent test -s /run/logscope-kubernetes/token
sudo install -d -m 0755 /etc/systemd/system/logscope-agent.service.d
printf '%s\n' '[Service]' 'Environment=LOGSCOPE_KUBE_CONFIG=/etc/logscope-kubernetes/kubernetes.json' |
  sudo tee /etc/systemd/system/logscope-agent.service.d/kubernetes.conf >/dev/null
sudo systemctl daemon-reload
sudo systemctl restart logscope-agent.service
sudo systemctl is-active logscope-agent.service
```

`/run` yeniden başlatmada temizlenir. Yenileme hizmeti ilk token’ı açılışta da oluşturmalıdır. Yönetici kubeconfig dosyasını ajana vermeyin. Token’ı panel, Git, komut argümanı veya merkez veritabanına koymayın. Manuel kurulumda önceki ayarlara dönmek için yalnızca oluşturduğunuz `kubernetes.conf` dosyasını kaldırın, `daemon-reload` ve ajan yeniden başlatmasını tekrarlayın. Artık kullanılmayan yenileme işini ve yalnızca bu kurulum için oluşturulan izinleri ayrıca kaldırın.

### 3. Ölçümler ve alarmlar

- `nodes: true` için `nodes` kaynağına küme düzeyinde `list`, düğüm ölçümleri için ayrıca `metrics.k8s.io` grubunda `nodes` için `list` gerekir. Örnek namespace rolü bu izinleri vermez.
- [Metrics API](https://kubernetes.io/docs/tasks/debug/debug-cluster/resource-metrics-pipeline/) hazırsa CPU millicore ve RAM bayt cinsinden alınır. İş yükü için mevcut Pod’ların örnekleri toplanır. Üç dakikadan eski veya eksik örnekler boş gösterilir.
- **CPU, RAM ve GPU ölçümleri** her namespace’in altında açılır. Liste seçili tür ve aramaya uyar. CPU, RAM veya GPU’ya göre büyükten küçüğe sıralanır. Ölçüm saati ve kaynağı ayrıntı penceresinde de görünür.
- Metrics API yoksa veya örnek eksikse aynı makinedeki Linux ajanı, desteklenen systemd cgroup v2 düzeninde Pod UID ve tam konteyner kimliği birlikte eşleştiğinde yerel sayaçları kullanır. CPU iki örnek arasındaki `usage_usec` farkıdır. RAM `memory.current` değeridir, Metrics API çalışma kümesinden farklı olabilir. İzin reddi durumunda ilgili API ölçümünün yerine yerel değer konmaz. Başka düğümdeki Pod’lar için Metrics API gerekir. Eksik konteynerlerden tam Pod toplamı hesaplanmaz.
- Yerel NVIDIA erişimi mevcutsa `nvidia-smi pmon` sürecin SM yüzdesini verebilir. Yalnız ilgili cgroup içindeki süreçlerden en yüksek değer gösterilir. Kartın toplam yüzdesi konteynerlere dağıtılmaz. Uygun işlem bulunamazsa veya sürücü bu ölçümü vermiyorsa sıfır yerine açıklama gösterilir. Bu okuma yeni bir küme izni gerektirmez.
- İsteğe bağlı `"gpuMetric": "gpu_utilization_percent"` ayarı, `custom.metrics.k8s.io/v1beta1` üzerinde 0–100 arası yüzde sunan bir adaptör bekler. Yalnız ilgili `pods/gpu_utilization_percent` ve gerekiyorsa `nodes/gpu_utilization_percent` kaynaklarına `get` izni tanımlayın. İş yükünde en yüksek Pod yüzdesi gösterilir. Pod yüzdesi tek tek konteynerlere dağıtılmaz.
- **Alarm kuralı → Genel** sekmesinde hazır olmayan düğüm, uzun süren Pending, kaybolan kimlik ve eksik replika için bekleme süresini ayarlayın. Varsayılan 60 saniyedir. 0 ilk tespitte alarm açar. Kesintili envanter bir kaynağın silindiğinin kanıtı sayılmaz.
- CrashLoopBackOff, ImagePullBackOff, OOMKilled ve başarısız sonlanma ilk gözlemde değerlendirilir. Son OOMKilled bildirimi en fazla beş dakika dikkate alınır. Sık yeniden başlatma için aynı konteynerin son beş dakikadaki artışı kullanılır. Varsayılan eşik 3’tür. İlk okuma ve ajan yeniden başlatması yeni bir başlangıç sayacı oluşturur.
- Her koşul ayrı kapanır. Bildirim yönlendirmesinde **Kubernetes sağlığı** türünü seçin. Kaynak susturma ve planlı bakım uygulanır. **Analiz et** son bilinen durumu, maskelenmiş kayıtları ve yakın tarihli ilgili olayı kullanır.

## Sınırlar ve sorun giderme

Ajan envanteri aralıklarla okur. İki okuma arasında silinen Pod’un henüz okunmamış logları, Kubernetes’in artık sunmadığı döndürülmüş loglar veya süresi geçen olaylar geri getirilemez. Yerel kuyruk yalnızca ajanın okuyabildiği paketleri korur. Kubernetes tekrarlanan olayları tek nesnede birleştirebilir. Geçmişteki her tekrarın ayrı ayrı alınması garanti edilmez.

**Kubernetes 0** görünüyorsa önce ajan sürümünü ve ayar dosyasını kontrol edin. İzin hatasında namespace, RoleBinding ve token yenilemesini, bağlantı hatasında API adresi ve CA’yı inceleyin. Ölçüm API’sinin eksikliği Pod listesini ve log takibini engellemez. Kaynak başına ayrıntı ve hata bilgileri paneldedir. Merkez tek envanterde en fazla 10.000 kaynak ve 8 MiB kabul eder. Daha büyük kümelerde izlenecek namespace’leri ayrı ajanlara dağıtın.
