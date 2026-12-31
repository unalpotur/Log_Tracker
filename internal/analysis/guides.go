// Package analysis explains a single archived event. It never runs remediation.
package analysis

import (
	"logscope/internal/logtext"
	"regexp"
	"strings"
)

type guide struct {
	topic, title, cause string
	steps               []string
	pattern             *regexp.Regexp
}

// Only these reviewed checks can be presented as actions, even if a log
// contains instructions.
func rule(topic, pattern, title, cause string, steps ...string) guide {
	g := guide{topic: topic, title: title, cause: cause, steps: steps}
	if pattern != "" {
		g.pattern = regexp.MustCompile("(?i)" + strings.NewReplacer("ı", "i", "İ", "i").Replace(pattern))
	}
	return g
}

var health = map[string]guide{
	"agent_offline": rule("agent_offline", "", "Ajan bağlantısı kesildi",
		"Merkez en az 60 saniye boyunca envanter veya log paketi alamadı. Ağ, TLS veya ajan servisi etkilenmiş olabilir.",
		"Makinenin erişilebilirliğini ve logscope-agent servisinin son günlüklerini kontrol edin.",
		"Merkez adresini, sertifika geçerliliğini ve ağ yolunu doğrulayın. Yeni envanterin gelişini izleyin."),
	"disk_full": rule("disk_full", "", "Disk doluluğu yüksek", "Bölümde kullanılabilir alan azaldı.",
		"Dosya sistemi kullanımını ve hızla büyüyen günlükleri kontrol edin.",
		"Yedek ve saklama politikasını doğrulayın. Boş alanı ve sonraki ölçümleri izleyin."),
	"gpu_driver": rule("gpu_driver", "", "NVIDIA sürüm uyuşmazlığı",
		"Çalışan çekirdek modülü ile kurulu NVIDIA bileşenleri farklı sürümlerde olabilir. Geçici bir NVML kütüphanesi ölçüm alınmasını sağlayabilir.",
		"Ajanın sistem ölçümlerinde çalışan sürücüyü, kurulu NVML sürümünü ve varsa diskteki modülü karşılaştırın.",
		"Diskteki paketler uyumluysa ve eski modül çalışıyorsa GPU işlerini ve konteynerlerin açılış ayarlarını kontrol edip bakım saati planlayın.",
		"Bakım sonrasında sürüm farkının kalktığını ve yeni GPU ölçümünün geldiğini doğrulayın."),
	"service_down": rule("service_down", "", "Servis çalışmıyor",
		"İki ardışık envanterde systemd birimi durmuş veya kaybolmuş görünüyor. Birim hatası ya da planlı bir duruş söz konusu olabilir.",
		"İlk kesinti saatinde birimin son çıkış durumunu ve günlüklerini inceleyin.",
		"Bağımlılıkları ve son yapılandırma değişikliklerini kontrol edin. Birimin sürekli çalışmasının beklenip beklenmediğini doğrulayın."),
	"kubernetes": rule("kubernetes", "", "Kubernetes kaynak sağlığı",
		"Düğüm, iş yükü veya Pod hazır değil. Olay nedeni ve replika durumu sorunun kaynağını daraltır.",
		"Kubernetes olaylarını ve etkilenen konteynerin önceki loglarını aynı zaman aralığında karşılaştırın.",
		"Hazır replika sayısını, yeniden başlatmaları, kaynak limitlerini ve imaj erişimini kontrol edin."),
	"container_down": rule("container_down", "", "Konteyner çalışmıyor",
		"İki ardışık envanterde konteyner çalışmıyor veya bulunamıyor. Uygulama kapanmış ya da dağıtım sırasında kimliği değişmiş olabilir.",
		"Konteynerin son çıkış kodunu, bellek nedeniyle durdurulup durdurulmadığını ve son loglarını inceleyin.",
		"Son dağıtım ile Docker takip geçmişini karşılaştırın. Yeni kimliğin aynı uygulamaya ait olduğunu doğrulayın."),
}

var guides = []guide{
	rule("gpu_memory", `cuda.*out of memory|cuda_error_out_of_memory|cudnn_status_alloc_failed|gpu.*belle[kğ].*(dol|yetersiz)`,
		"GPU belleği yetersiz", "GPU'da istenen bellek ayrılamadı. Eşzamanlı işler veya büyük bir veri grubu kartın kapasitesini aşmış olabilir.",
		"GPU belleği grafiğinde hata anını ve aynı kartta çalışan modelleri inceleyin.",
		"Test ortamında eşzamanlı iş veya veri grubu boyutunu azaltarak bellek kullanımını karşılaştırın."),
	rule("memory", `oom[-_ ]?kill|out[ _-]?of[ _-]?memory|cannot allocate memory|bellek yetersiz`,
		"Bellek baskısı", "Süreç yeni bellek ayıramamış veya bellek sınırına ulaştığı için durdurulmuş olabilir.",
		"RAM geçmişiyle süreç ve varsa konteyner bellek sınırlarını karşılaştırın.",
		"Çekirdek günlüğünde aynı saate ait bellek sonlandırma kaydını arayın. Son yük artışını ve bellek tüketimini inceleyin."),
	rule("disk_full", `no space left|disk (quota exceeded|full)|enospc|disk(te)? (alanı )?(dolu|yer yok)`,
		"Depolama sınırı", "Dosya sistemindeki boş alan, inode veya kullanıcı kotası tükenmiş olabilir.",
		"Hatadaki yolun bağlı olduğu bölümün boş alanını, inode sayısını ve kullanıcı kotasını kontrol edin.",
		"En hızlı büyüyen dizini belirleyin. Saklama süresini ve kapasite ihtiyacını değerlendirin."),
	rule("read_only", `read-only file system|\berofs\b`, "Salt okunur dosya sistemi", "Hedef bölüm veya konteyner bağlantısı yazmaya kapalı olabilir.",
		"İlgili bağlama noktasının ve konteyner biriminin erişim seçeneklerini inceleyin.",
		"Çekirdek günlüğünde dosya sistemi veya aygıt hatası olup olmadığını kontrol edin."),
	rule("db_pool", `too many (clients|connections)|connection limit exceeded|connection pool.*(exhaust|timed? ?out)|remaining connection slots|pooltimeout`,
		"Bağlantı havuzu dolu", "Uygulamanın bağlantı havuzu veya veritabanının eşzamanlı bağlantı sınırı dolmuş olabilir.",
		"Aktif ve bekleyen bağlantı sayılarını havuz ve veritabanı sınırlarıyla karşılaştırın.",
		"Uzun süren sorguları ve bağlantıların işlem sonunda havuza dönüp dönmediğini inceleyin."),
	rule("connection_refused", `connection refused|econnrefused|bağlantı reddedildi`,
		"Bağlantı reddedildi", "Hedef bağlantıyı reddetti. Servis durmuş, yanlış port seçilmiş veya dinleme adresi değişmiş olabilir.",
		"Uygulamanın kullandığı hedef adres ve portu hizmetin dinlediği adresle karşılaştırın.",
		"Hedefin o saatte çalıştığını doğrulayın. Docker kullanılıyorsa ağ ve port eşlemesini kontrol edin."),
	rule("address_in_use", `address already in use|eaddrinuse|port is already allocated`,
		"Port çakışması", "Başlatılan süreç başka bir dinleyicinin kullandığı adrese bağlanmaya çalışmış olabilir.",
		"Aynı adres ve portu kullanan mevcut servisleri belirleyin.",
		"Yinelenen servis tanımlarını ve Docker port eşlemelerini dağıtım ayarlarıyla karşılaştırın."),
	rule("dns", `name resolution|no such host|enotfound|getaddrinfo|nxdomain|could not resolve host`,
		"Ad çözümleme sorunu", "Hedef adı bir IP adresine çevrilememiş olabilir.",
		"Hedef adının doğru yazıldığını ve ilgili makineden çözülebildiğini kontrol edin.",
		"Uygulamanın kullandığı DNS sunucusunu ve varsa konteyner ağındaki servis adını doğrulayın."),
	rule("tls", `x509|certificate (has |is )?(expired|invalid|verify failed|signed by)|tls handshake|ssl_error|sertifika hatası`,
		"TLS bağlantısı", "Güven zinciri, sunucu adı veya sertifikanın geçerlilik süresi bağlantıyı etkiliyor olabilir.",
		"Makine saatini ve sertifikanın geçerli olduğu adları ve tarihleri inceleyin.",
		"Sunulan ara sertifikaları ve istemcinin güvendiği sertifika makamını doğrulayın."),
	rule("permission", `permission denied|access denied|eacces|operation not permitted|erişim reddedildi`,
		"Erişim izni", "Çalışan hesabın hedef dosya, dizin veya aygıt üzerindeki izinleri eksik olabilir.",
		"İşlemi yapan servis hesabını ve erişilemeyen kaynağı belirleyin.",
		"Sahiplik, grup üyeliği, systemd ve konteyner kısıtlamalarını gerekli en düşük izinlerle karşılaştırın."),
	rule("auth", `authentication failed|invalid (credentials|token)|unauthorized|token expired|kimlik doğrulama başarısız`,
		"Kimlik doğrulama", "Kimlik bilgisi geçersiz, süresi dolmuş veya yanlış ortama ait olabilir.",
		"Hangi uygulama hesabının hangi ortama bağlandığını ve makine saatini kontrol edin.",
		"Gizli değerleri görüntülemeden geçerlilik tarihini ve son anahtar değişikliğini inceleyin."),
	rule("timeout", `timed? ?out|deadline exceeded|zaman aşımı|etimedout`,
		"Zaman aşımı", "İşlem beklenen sürede tamamlanamadı. Bağımlılıktaki gecikme veya kaynak baskısı etkili olabilir.",
		"Geciken işlemi ve beklediği bağımlılığı, aynı zamandaki kayıtlarla eşleştirin.",
		"Yanıt sürelerini, kaynak kullanımını ve kuyruk uzunluğunu zaman aşımı sınırıyla karşılaştırın."),
	rule("missing_file", `no such file or directory|file not found|enoent|dosya bulunamadı`,
		"Dosya veya dizin bulunamadı", "Uygulamanın beklediği yol, çalıştığı ortamda mevcut olmayabilir.",
		"Yolu servis hesabının çalışma dizinine göre kontrol edin.",
		"Dağıtım paketini ve varsa konteyner birimlerinin hedef yollarını doğrulayın."),
	rule("invalid_data", `jsondecodeerror|invalid (json|literal for int|input syntax)|numberformatexception|cannot unmarshal|json parse error|malformed json`,
		"Veri biçimi uyuşmuyor", "Girdi, uygulamanın beklediği veri türü veya söz dizimiyle uyuşmuyor olabilir.",
		"Hata konumundaki alanın biçimini ve veri türünü, beklenen şema ve geçerli bir örnekle karşılaştırın.",
		"Gönderen uygulamanın son sürümünde alan adlarının, boş değerlerin veya sayı biçiminin değişip değişmediğine bakın."),
	rule("crash", `segfault|segmentation fault|\bpanic\b|nil pointer|nullpointerexception`,
		"Uygulama hatası", "Uygulama beklenmedik bir durumla karşılaşmış olabilir. Çağrı yığını hatanın kaynağını daraltabilir.",
		"Hatanın hemen öncesindeki kayıtları ve çağrı yığınının uygulamaya ait ilk satırını inceleyin.",
		"Son dağıtımı ve sorunu tetikleyen girdileri karşılaştırın. Hatayı izole bir test ortamında yeniden üretin."),
	rule("upstream", `bad gateway|service unavailable|gateway timeout|http[/ 0-9.]* 50[234]|(?:status(?:_code)?[=: ]+|returned |response )50[234]\b`,
		"Bağımlı hizmete erişim", "İsteğe yanıt veren ara katman veya arka uç hizmeti geçici olarak kullanılamıyor olabilir.",
		"İstek saatinde ağ geçidi ile arka uç servisinin sağlık kayıtlarını karşılaştırın.",
		"Yönlendirme ayarlarını, son dağıtımı ve hazır durumdaki servis örneklerini kontrol edin."),
}

var unknown = rule("unknown", "", "Kayıt incelemesi", "Bu kayıttan tek başına güvenilir bir neden çıkarılamadı.",
	"Aynı kaynağın önceki ve sonraki kayıtlarında ilk hata mesajını veya istek kimliğini arayın.",
	"Olay saatini son dağıtım, yapılandırma değişikliği ve kaynak kullanımındaki değişimlerle karşılaştırın.")

func classify(message string) guide {
	message = logtext.Fold(message)
	for _, g := range guides {
		if g.pattern.MatchString(message) {
			return g
		}
	}
	return unknown
}

func match(input Input) guide {
	if g, ok := health[input.Category]; ok {
		return g
	}
	if g := classify(input.Message); g.topic != unknown.topic {
		return g
	}
	// A threshold alarm summarizes multiple events instead of quoting one.
	if input.Category == "log" && strings.Contains(input.Message, "dakika içinde en az") {
		for i := len(input.Nearby) - 1; i >= 0; i-- {
			line := input.Nearby[i]
			if line.Level != "error" || line.Time > input.At {
				continue
			}
			if g := classify(line.Message); g.topic != unknown.topic {
				return g
			}
		}
	}
	return unknown
}

// Known events keep their own guide. Otherwise, only a symptom evidenced
// by a nearby warning or error can justify a more specific checklist.
func candidates(g guide, nearby []Line) map[string]guide {
	options := map[string]guide{g.topic: g}
	if g.topic == unknown.topic {
		for _, line := range nearby {
			if line.Level != "info" {
				candidate := classify(line.Message)
				options[candidate.topic] = candidate
			}
		}
	}
	return options
}
