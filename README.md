# Logscope

Logscope, Linux makinelerindeki **seçili systemd servislerinin, [izin verilen log dosyalarının](docs/ISLETIM.md#dosya-takibi), Docker konteynerlerinin ve [Kubernetes kaynaklarının](docs/ISLETIM.md#kubernetes-takibi)** yeni loglarını tek sunucuda toplar. Operatör web panelinden bir ajana girer, kaynak satırında **Takip et** seçer ve logları merkezi arşivde arar. Panel hata ve kritik kayıtların yanı sıra ajan bağlantısı kesildiğinde veya takip edilen kaynak durduğunda alarm açar. Kaynak başına hata eşiği tanımlanabilir. Telegram, e-posta ve webhook bildirimlerini [müşteri grubuna, ajana veya kaynağa göre yönlendirebilirsiniz](docs/ISLETIM.md#bildirim-yönlendirme). [Planlı bakım](docs/ISLETIM.md#planlı-bakım) sırasında seçtiğiniz makinenin veya kaynağın bildirimlerini geçici olarak bekletebilirsiniz.

**Ajanlar → Sistem ölçümleri** ekranında CPU, RAM, disk ve NVIDIA GPU kullanımını makineler arasında karşılaştırabilirsiniz. Bir makineyi açarak son 24 saatin grafiğini ve ölçüm tablosunu inceleyebilirsiniz.

Bir alarmı veya log satırını açıp **Analiz et** seçerek [olası nedeni ve önerilen adımları](docs/ISLETIM.md#hata-analizi) görebilirsiniz. Alarm kuralları modeli çalıştırmaz. İsteğe bağlı model, merkezde ilk analiz veya deneme isteğinde yüklenir ve 90 saniye kullanılmazsa bellekten çıkar.

[Erişim yönetimi](docs/KURULUM.md#kullanıcılar-ve-müşteri-grupları) ile her kullanıcıya kendi hesabını verin. Operatörler ve izleyiciler yalnızca sorumlu oldukları müşteri gruplarındaki ajanları görür. Yöneticiler panelde yapılan değişiklikleri [denetim günlüğünde](docs/KURULUM.md#denetim-günlüğü) inceleyebilir.

[İki adımlı girişi](docs/KURULUM.md#iki-adımlı-giriş) etkinleştirdiğinizde kurtarma kodunu güvenli bir yerde saklayın. Cihaz ve kod birlikte kaybolursa sunucu yöneticisi [yerel kurtarma işlemini](docs/SORUN-GIDERME.md#hesap-kurtarma) uygulayabilir. [Mesaj maskelemesini](docs/ISLETIM.md#mesaj-maskeleme) örnek bir kayıtla deneyebilirsiniz.

**İlk sürüm** — Linux amd64 ve arm64. Merkezde Go API, gömülü React paneli ve yerel diskte SQLite bulunur. **Ajan kur** ekranından IP, kullanıcı adı ve SSH parolası veya özel anahtarla tek bir Linux makinesine kurulum yapabilirsiniz. Merkez kurulumdan sonra SSH bağlantısını kapatır. Takip için ajan kendi HTTPS bağlantısını açar. Ajan gelen bağlantılar için port açmaz. Merkeze ulaşamadığında seçili kaynakları [yerel log kuyruğuna](docs/KURULUM.md#yerel-log-kuyruğu) yazabilir.

[Geliştirme fazları](PLAN.md) · [API ve örnek istekler](docs/API.md) · [Pilot kontrol listesi](docs/PILOT.md) · [MIT lisansı](LICENSE)

![Örnek verilerle Logscope genel bakış ekranı](docs/overview.png)

## Başlangıç

| İşlem | Rehber |
|---|---|
| Paketi doğrulama, merkez kurulumu, hesaplar ve Linux ajanları | [Kurulum](docs/KURULUM.md) |
| Takip, log arama, alarm kuralları, bildirimler, analiz ve yedekleme | [İşletim](docs/ISLETIM.md) |
| Servis, Docker, GPU, Kubernetes ve bağlantı sorunları | [Sorun giderme](docs/SORUN-GIDERME.md) |
| Namespace erişimi, Pod logları ve RBAC | [Kubernetes](docs/KUBERNETES.md) |

Hazır Linux paketini doğrulayıp açtıktan sonra yerel demoyu çalıştırın.

```bash
./logscope-server -demo
```

[Yerel paneli açın](http://127.0.0.1:8080). Demo geçici örnek veriler kullanır. Gerçek makineler için [HTTPS merkezini kurun](docs/KURULUM.md#birden-çok-makineden-erişim). **Ajan kur** ekranından SSH kimliğini doğrulayıp ajanı yükleyin. Kaynağınız için **Takip et** seçin ve yeni bir kaydı **Log arşivi** ekranında doğrulayın.

## Geliştirme

Kaynak dizininde `./scripts/build.sh` ile derleyin. `./scripts/check.sh` ile tam test paketini çalıştırın. [Araçlar ve paketleme](docs/KURULUM.md#denetim-ve-paketleme) bölümünde gereksinimler ve komutlar bulunur.

Mevcut kurulumu yükseltmeden önce [veritabanını ve anahtarını yedekleyin](docs/ISLETIM.md#yedek-ve-anahtar-yenileme).

## Katkı ve lisans

Hata bildirimleri ve öneriler için [GitHub'da bir issue açabilirsiniz](https://github.com/unalpotur/Log_Tracker/issues). Kod katkıları için değişikliği ve test sonuçlarını açıklayan bir pull request gönderin. Log örneklerinden parolaları, erişim anahtarlarını ve kişisel verileri çıkarın.

Logscope [MIT lisansıyla](LICENSE) yayımlanır. Linux paketindeki üçüncü taraf bileşenlerin kendi lisans metinleri `licenses/` dizinindedir.
