package main

import (
	"GOamsAPI/controllers"
	"GOamsAPI/database"
	"GOamsAPI/middleware"
	"GOamsAPI/shopee"
	"GOamsAPI/tiktok"
	"context"
	"crypto/tls"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/gorilla/mux"
	"github.com/joho/godotenv"
	"github.com/rs/cors"
	"github.com/sirupsen/logrus"
	"github.com/spf13/viper"
	"github.com/streadway/amqp"
)

// Struktur Config untuk membaca konfigurasi dari YAML
type Config struct {
	Port                 int    `mapstructure:"port"`
	ConnectionString     string `mapstructure:"connection_string"`
	RbacConnectionString string `mapstructure:"rbac_connection_string"`

	Redis struct {
		URL string `mapstructure:"url"`
	} `mapstructure:"redis"`

	RabbitMQ struct {
		OnlineSales struct {
			URL   string `mapstructure:"url"`
			Queue string `mapstructure:"queue"`
		} `mapstructure:"online_sales"`
	} `mapstructure:"rabbitmq"`

	Shopee struct {
		PartnerID  int    `mapstructure:"partner_id"`
		PartnerKey string `mapstructure:"partner_key"`
		Host       string `mapstructure:"host"`
		ShopID     int    `mapstructure:"shop_id"`
	} `mapstructure:"shopee"`

	TikTok struct {
		AppKey      string `mapstructure:"app_key"`
		AppSecret   string `mapstructure:"app_secret"`
		ServiceID   string `mapstructure:"service_id"`
		APIHost     string `mapstructure:"api_host"`
		AuthHost    string `mapstructure:"auth_host"`
		AuthPage    string `mapstructure:"auth_page"`
		RedirectURI string `mapstructure:"redirect_uri"`
	} `mapstructure:"tiktok"`
}

var AppConfig *Config
var redisClient *redis.Client
var rabbitConn *amqp.Connection
var rabbitChannel *amqp.Channel

// redisEnabled — Redis AMS (TLS) for regional live dashboard cache + ESS OTP, etc.
const redisEnabled = true

// Load konfigurasi dari config.yaml; env REDIS_URL overrides redis.url (Coolify/Render).
func LoadAppConfig() (*Config, error) {
	log.Println("Loading Server Configurations...")
	viper.SetConfigName("config") // Sesuai dengan nama file tanpa ekstensi
	viper.SetConfigType("yaml")   // Format file YAML
	viper.AddConfigPath(".")      // Lokasi file

	if err := viper.ReadInConfig(); err != nil {
		return nil, err
	}

	var config Config
	if err := viper.Unmarshal(&config); err != nil {
		return nil, err
	}

	if u := strings.TrimSpace(os.Getenv("REDIS_URL")); u != "" {
		config.Redis.URL = u
		log.Println("Redis URL: using REDIS_URL from environment")
	}
	if k := strings.TrimSpace(os.Getenv("SHOPEE_PARTNER_KEY")); k != "" {
		config.Shopee.PartnerKey = k
	}
	if k := strings.TrimSpace(os.Getenv("TIKTOK_APP_KEY")); k != "" {
		config.TikTok.AppKey = k
	}
	if k := strings.TrimSpace(os.Getenv("TIKTOK_APP_SECRET")); k != "" {
		config.TikTok.AppSecret = k
	}
	if k := strings.TrimSpace(os.Getenv("TIKTOK_SERVICE_ID")); k != "" {
		config.TikTok.ServiceID = k
	}

	return &config, nil
}

// Fungsi untuk menghubungkan ke Redis — coba beberapa varian TLS/user (Coolify internal vs public).
func connectToRedis(rawURL string) *redis.Client {
	if !redisEnabled {
		logrus.Warn("Redis dinonaktifkan sementara; koneksi dilewati")
		return nil
	}
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		logrus.Warn("Redis URL kosong; koneksi dilewati")
		return nil
	}

	candidates := redisURLCandidates(rawURL)
	var lastErr error
	for _, cand := range candidates {
		client, err := dialRedisCandidate(cand)
		if err != nil {
			lastErr = err
			logrus.Warnf("Redis dial fail [%s]: %v", cand.label, err)
			continue
		}
		pingCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		err = client.Ping(pingCtx).Err()
		cancel()
		if err != nil {
			lastErr = err
			logrus.Warnf("Redis ping fail [%s]: %v", cand.label, err)
			_ = client.Close()
			continue
		}
		logrus.Infof("Redis AMS connected via %s", cand.label)
		return client
	}
	if lastErr != nil {
		logrus.Errorf("Redis AMS semua candidate gagal (terakhir: %v)", lastErr)
	}
	return nil
}

type redisCandidate struct {
	label  string
	rawURL string
	useTLS bool
}

func redisURLCandidates(raw string) []redisCandidate {
	out := make([]redisCandidate, 0, 6)
	seen := map[string]bool{}
	add := func(label, u string, useTLS bool) {
		key := u + "|" + fmt.Sprintf("%v", useTLS)
		if u == "" || seen[key] {
			return
		}
		seen[key] = true
		out = append(out, redisCandidate{label: label, rawURL: u, useTLS: useTLS})
	}

	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		add("as-is+tls", raw, true)
		add("as-is+plain", raw, false)
		return out
	}
	user := ""
	pass := ""
	if u.User != nil {
		user = u.User.Username()
		pass, _ = u.User.Password()
	}
	host := u.Host
	path := u.Path
	if path == "" {
		path = "/0"
	}

	mk := func(scheme, username string) string {
		auth := ""
		if username != "" {
			if pass != "" {
				auth = url.UserPassword(username, pass).String() + "@"
			} else {
				auth = url.User(username).String() + "@"
			}
		}
		return scheme + "://" + auth + host + path
	}

	// Prefer URL as given
	add("given+tls", raw, true)
	add("given+plain", raw, false)

	// Coolify internal often speaks plain Redis on :6380 despite rediss:// label
	add("redis+plain", mk("redis", user), false)
	add("redis+tls", mk("redis", user), true)
	add("rediss+tls", mk("rediss", user), true)

	// Public AMS historically accepts user "default"
	if !strings.EqualFold(user, "default") && pass != "" {
		add("default+tls", mk("rediss", "default"), true)
		add("default+plain", mk("redis", "default"), false)
		add("default+redis-tls", mk("redis", "default"), true)
	}
	return out
}

func dialRedisCandidate(c redisCandidate) (*redis.Client, error) {
	options, err := redis.ParseURL(c.rawURL)
	if err != nil {
		return nil, err
	}
	if c.useTLS {
		if options.TLSConfig == nil {
			options.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
		}
		options.TLSConfig.InsecureSkipVerify = true
		// ServerName from host without port helps some Coolify TLS setups
		if h, _, splitErr := splitHostPortSafe(options.Addr); splitErr == nil && h != "" {
			options.TLSConfig.ServerName = h
		}
	} else {
		options.TLSConfig = nil
	}
	options.DialTimeout = 8 * time.Second
	options.ReadTimeout = 6 * time.Second
	options.WriteTimeout = 6 * time.Second
	return redis.NewClient(options), nil
}

func splitHostPortSafe(addr string) (string, string, error) {
	if strings.HasPrefix(addr, "[") {
		return net.SplitHostPort(addr)
	}
	if !strings.Contains(addr, ":") {
		return addr, "", nil
	}
	return net.SplitHostPort(addr)
}

// maskRedisURL hides password for logs: rediss://user:***@host:port/db
func maskRedisURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "(unparseable)"
	}
	if u.User != nil {
		user := u.User.Username()
		u.User = url.UserPassword(user, "***")
	}
	return u.String()
}

// Fungsi untuk menghubungkan ke RabbitMQ
func connectToRabbitMQ(url string) (*amqp.Connection, *amqp.Channel, error) {
	conn, err := amqp.Dial(url)
	if err != nil {
		logrus.Errorf("Gagal terhubung ke RabbitMQ: %v", err)
		return nil, nil, err
	}

	ch, err := conn.Channel()
	if err != nil {
		conn.Close()
		logrus.Errorf("Gagal membuka channel: %v", err)
		return nil, nil, err
	}

	return conn, ch, nil
}
func main() {
	// Load local .env if present (Render injects env vars directly)
	_ = godotenv.Load()

	// Memuat konfigurasi
	config, err := LoadAppConfig()
	if err != nil {
		logrus.Fatal("Gagal memuat konfigurasi:", err)
	}
	AppConfig = config
	shopee.Init(shopee.Config{
		PartnerID:  AppConfig.Shopee.PartnerID,
		PartnerKey: AppConfig.Shopee.PartnerKey,
		Host:       AppConfig.Shopee.Host,
		ShopID:     AppConfig.Shopee.ShopID,
	})
	tiktok.Init(tiktok.Config{
		AppKey:      AppConfig.TikTok.AppKey,
		AppSecret:   AppConfig.TikTok.AppSecret,
		ServiceID:   AppConfig.TikTok.ServiceID,
		APIHost:     AppConfig.TikTok.APIHost,
		AuthHost:    AppConfig.TikTok.AuthHost,
		AuthPage:    AppConfig.TikTok.AuthPage,
		RedirectURI: AppConfig.TikTok.RedirectURI,
	})

	// Menghubungkan ke Database
	database.Connect(AppConfig.ConnectionString)
	database.ConnectRbca(AppConfig.RbacConnectionString)

	// Menghubungkan ke Redis AMS (skip cache if ping fails — dashboard falls back to SQL)
	redisURL := strings.TrimSpace(AppConfig.Redis.URL)
	if u := maskRedisURL(redisURL); u != "" {
		logrus.Infof("Redis AMS target: %s", u)
	}
	// connectToRedis already tries TLS/plain + username variants and pings
	redisClient = connectToRedis(redisURL)
	if redisClient != nil {
		defer redisClient.Close()
		controllers.InitRegionalDashboardCache(redisClient)
		go controllers.StartRegionalDashboardRefresher(20 * time.Second)
		go controllers.StartRegOmniRealtimeWarmer()
		go controllers.StartRegOmniClosingUlangPoller()
	} else {
		logrus.Warn("Redis AMS client nil — omni realtime cache/warmer tidak jalan")
	}

	// Menghubungkan ke RabbitMQ
	rabbitConn, rabbitChannel, err = connectToRabbitMQ(AppConfig.RabbitMQ.OnlineSales.URL)
	if err != nil {
		logrus.Fatal("Gagal menghubungkan ke RabbitMQ:", err)
	}
	defer rabbitConn.Close()
	defer rabbitChannel.Close()

	// Initialize Router
	router := mux.NewRouter().StrictSlash(true)
	router.HandleFunc("/", controllers.HelloWorld).Methods("GET")

	// Initialize StockKingController with RedisClient
	stockKingController := &controllers.StockKingController{
		RedisClient: redisClient,
		RabbitMQ:    rabbitChannel,
	}
	// Register Routes
	RegisterProductRoutes(router, redisClient)
	RegisterRbcaRoutes(router)
	RegisterHrdRoutes(router)
	RegisterRegionalRoutes(router)
	RegisterMarcommRoutes(router)
	RegisterStoreRoutes(router)
	RegisterUserRoutes(router)
	RegisterEssAndroidRoutes(router)
	RegisterESSRoutes(router, redisClient)
	RegisterStockRealtimeRoutes(router, stockKingController)
	RegisterEssAndroidSORoutes(router)
	RegisterShopeeStockRoutes(router)
	RegisterNewPosRoutes(router)
	RegisterEmployeeRoutes(router)
	// RegisterRabbitmq(router)

	// CORS Middleware
	c := cors.New(cors.Options{
		AllowedOrigins:   []string{"*"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Content-Type", "Authorization", "X-API-Key"},
		AllowCredentials: true,
		Debug:            false,
	})

	// Wrap Router dengan CORS Middleware
	handler := c.Handler(router)

	// Start Server
	port := fmt.Sprintf(":%d", AppConfig.Port)
	logrus.Infof("Server berjalan di port %s", port)
	log.Fatal(http.ListenAndServe(port, handler))
}

// RABBITMQ
// func RegisterRabbitmq(router *mux.Router) {

// 	// Inisialisasi RabbitMQ
// 	rabbitClient, err := rabbitmq.NewRabbitMQClient("ereceipt_queue", "amqp://guest:guest@localhost:5672/")
// 	if err != nil {
// 		log.Fatalf("Gagal menghubungkan ke RabbitMQ: %v", err)
// 	}
// 	defer rabbitClient.Close()
// 	//END RABBIT CONNECTION

// 	http.HandleFunc("/push-email", func(w http.ResponseWriter, r *http.Request) {
// 		if r.Method != http.MethodPost {
// 			http.Error(w, "Hanya metode POST yang diizinkan", http.StatusMethodNotAllowed)
// 			return
// 		}

// 		var email rabbitmq.Email
// 		if err := json.NewDecoder(r.Body).Decode(&email); err != nil {
// 			http.Error(w, "Gagal membaca body: "+err.Error(), http.StatusBadRequest)
// 			return
// 		}

// 		if err := rabbitClient.PushEmail(email); err != nil {
// 			http.Error(w, "Gagal mengirim pesan ke RabbitMQ: "+err.Error(), http.StatusInternalServerError)
// 			return
// 		}

// 		w.WriteHeader(http.StatusOK)
// 		fmt.Fprintln(w, "Email berhasil dikirim ke RabbitMQ")
// 	})

// 	log.Println("API server berjalan di port 8080...")
// 	if err := http.ListenAndServe(":8080", nil); err != nil {
// 		log.Fatalf("Gagal menjalankan server: %v", err)
// 	}
// }

func RegisterStockRealtimeRoutes(router *mux.Router, stockKingController *controllers.StockKingController) {
	// STORE LAST STOCK
	// SP: xsp_realtime_stock_online_by_article_getrows (@p_store_id, @p_article, @p_size, @p_color, @bitparam)
	router.HandleFunc("/api/global/stock/o/", stockKingController.GetGlobalStockOnline).Methods("GET")
	router.HandleFunc("/api/global/stock/r/store/", stockKingController.GetGlobalStockPLUStore).Methods("GET")
	// CEK VARIANT COLOR AND SIZE BY ARTICLE
	router.HandleFunc("/api/article/variant/", stockKingController.GetVariantByArticle).Methods("GET")
	// SP: xsp_catalog_get_data_harga_dan_diskon_getrows (@p_tipe, @p_id_store, @p_brand, @bitparam)
	// tipe=catalog → brand wajib
	router.HandleFunc("/api/article/catalog/harga-diskon", stockKingController.GetCatalogHargaDiskon).Methods("GET")

	// CHECKOUT IN WEB STORE
	router.HandleFunc("/api/shopping/checkout", stockKingController.PushCheckOut).Methods("POST")
	// CALLBACK EXPIRED/CANCEL/SUCCESS TRANSACTION
	router.HandleFunc("/api/shopping/transaction/callback", stockKingController.TransactionStatus).Methods("POST")
	// GET ONLINE ORDER
	router.HandleFunc("/api/transaction/report", stockKingController.TransactionReport).Methods("GET")
	// STORE WITH LATITUDE LONGITUDE

	router.HandleFunc("/api/shop/store", controllers.GetDropdownShopStoreIDLocation).Methods("GET")

}

// ANRDOID APP - SELF SERVICES
func RegisterEssAndroidRoutes(router *mux.Router) {
	//STORE LAST STOCK
	router.HandleFunc("/api/Ess/D/ActivitysHome", controllers.GetActivityHome).Methods("GET")
}

// ESS Mobile / Web API
func RegisterESSRoutes(router *mux.Router, redisClient *redis.Client) {
	controllers.InitESS(redisClient)

	// Public auth
	// SP: xsp_api_ess_login (@p_uid, @p_password, @bitparam)
	router.Handle("/api/v1/ess/auth/login", middleware.EssLoginFailedGuard(redisClient)(http.HandlerFunc(controllers.ESSLogin))).Methods("POST")
	// SP: xsp_api_ess_reset_password (@p_user_id, @bitparam)
	//untuk getOTP reset Password
	router.Handle("/api/v1/ess/auth/reset-password", middleware.EssResetPasswordRateLimit(redisClient)(http.HandlerFunc(controllers.ESSResetPassword))).Methods("POST")
	// Validasi OTP lokal Redis/memory (param: user, otp, type)
	// type=verify_email → exec xsp_api_ess_user_email_verify (@p_user_id, @p_email)
	router.Handle("/api/v1/ess/auth/otp-verify", middleware.EssOtpVerifyFailedGuard(redisClient)(http.HandlerFunc(controllers.ESSOtpVerify))).Methods("POST")
	// Public: setelah otp-verify sukses (flag Redis), tanpa JWT — user belum login.
	// SP: xsp_api_ess_change_password
	router.HandleFunc("/api/v1/ess/auth/change-password", controllers.ESSChangePassword).Methods("PUT")

	// Kirim OTP saja (type: forgot_password / change_email / verify_email / 2fa / change_pin)
	router.Handle("/api/v1/ess/auth/send-otp", middleware.EssResetPasswordRateLimit(redisClient)(http.HandlerFunc(controllers.ESSSendOTP))).Methods("POST")
	
	// Public tapi diamankan API Key (bukan JWT) — untuk sync mesin absensi
	// SP: xsp_api_ess_absensi_log (@p_nik, @p_nama, @p_tanggal, @p_mesin, @p_lokasi, @bitparam)
	router.Handle("/api/v1/ess/absensi/log", middleware.EssAPIKeyMiddleware(http.HandlerFunc(controllers.ESSAbsensiLog))).Methods("POST")

	essProtected := router.PathPrefix("/api/v1/ess").Subrouter()
	essProtected.Use(middleware.EssJWTMiddleware)

	// Auth (authenticated) — ganti password saat sudah login
	// SP: xsp_api_ess_user_change_password (@p_user_id, @p_current_password, @p_password, @bitparam)
	essProtected.HandleFunc("/user/change-password", controllers.ESSUserChangePassword).Methods("PUT")
	// SP: xsp_api_ess_reset_password_by_email (@p_user_id, @p_email, @p_type, @bitparam) — wajib JWT
	// email → p_type=email | newEmail → p_type=new
	essProtected.Handle("/auth/change-email", middleware.EssResetPasswordRateLimit(redisClient)(http.HandlerFunc(controllers.ESSResetPasswordByEmail))).Methods("POST")

	// Dashboard / Attendance / Profile
	// SP: xsp_api_ess_dashboard_info_getrow
	essProtected.HandleFunc("/dashboard/info", controllers.ESSDashboardInfo).Methods("GET")
	// SP: xsp_api_ess_attendance_getrows (@p_user, @p_periode, @bitparam)
	essProtected.HandleFunc("/attendance", controllers.ESSAttendance).Methods("GET")
	// SP: xsp_api_ess_profile_getrow
	essProtected.HandleFunc("/user/profile", controllers.ESSGetProfile).Methods("GET")
	// SP: xsp_api_update_profile_ess (@p_nik, @p_nick_name, @p_nama_lengkap, @p_email, @p_phone_number, @bitparam)
	essProtected.HandleFunc("/user/profile", controllers.ESSUpdateProfile).Methods("PUT")
	// SP: xsp_change_profile_photo_ess (@p_nikstr, @p_img) — upload Dropbox /ESS/{nik} - {nama}/profile
	essProtected.HandleFunc("/user/profile/photo", controllers.ESSUploadProfilePhoto).Methods("POST")
	// SP: xsp_api_ess_login_session_getrows (@p_user_id, @p_current_session, @bitparam)
	essProtected.HandleFunc("/user/sessions", controllers.ESSGetLoginSessions).Methods("GET")
	// SP: xsp_api_ess_login_session_revoke_others (@p_user_id, @p_current_session, @bitparam)
	essProtected.HandleFunc("/user/sessions/revoke-others", controllers.ESSRevokeOtherLoginSessions).Methods("POST")

	// Web Push + histori notifikasi
	// Env: VAPID_PUBLIC_KEY, VAPID_PRIVATE_KEY, VAPID_SUBJECT
	essProtected.HandleFunc("/notifications/vapid-public-key", controllers.ESSGetVAPIDPublicKey).Methods("GET")
	// SP: xsp_api_ess_push_subscribe
	essProtected.HandleFunc("/notifications/subscribe", controllers.ESSSubscribePush).Methods("POST")
	// SP: xsp_api_ess_push_unsubscribe
	essProtected.HandleFunc("/notifications/unsubscribe", controllers.ESSUnsubscribePush).Methods("POST")
	// SP: xsp_api_ess_notification_getrows
	essProtected.HandleFunc("/notifications", controllers.ESSGetNotifications).Methods("GET")
	// SP: xsp_api_ess_notification_read_all — daftarkan sebelum /{id}/read
	essProtected.HandleFunc("/notifications/read-all", controllers.ESSReadAllNotifications).Methods("PUT")
	// SP: xsp_api_ess_notification_read
	essProtected.HandleFunc("/notifications/{id}/read", controllers.ESSReadNotification).Methods("PUT")

	// Pengajuan
	// SP: xsp_api_ess_izin_getrows (@p_from_date, @p_to_date, @p_kategori, @p_nik, @bitparam)
	essProtected.HandleFunc("/izin", controllers.ESSGetIzin).Methods("GET")
	// SP: xsp_api_ess_izin_insert (@p_nikstr, @p_kategori, @p_from_date, @p_to_date, @p_jam_dari, @p_jam_sampai, @p_reason, @p_cre_ip_address, @p_cre_by, @p_cre_date, @bitparam)
	essProtected.HandleFunc("/izin", controllers.ESSCreateIzin).Methods("POST")
	// SP: xsp_api_ess_izin_update (@p_id, @p_nikstr, @p_kategori, @p_from_date, @p_to_date, @p_jam_dari, @p_jam_sampai, @p_reason, @p_cre_ip_address, @p_cre_by, @p_cre_date, @bitparam)
	essProtected.HandleFunc("/izin", controllers.ESSUpdateIzin).Methods("PUT")
	// SP: xsp_api_ess_izin_delete (@p_id, @bitparam)
	essProtected.HandleFunc("/izin", controllers.ESSDeleteIzin).Methods("DELETE")

	// Approval
	// SP: xsp_approval_api_ess_izin_getrows (@p_from_date, @p_to_date, @p_kategori, @p_dept, @p_nik, @bitparam)
	essProtected.HandleFunc("/approval/izin", controllers.ESSGetApprovalIzin).Methods("GET")
	// SP: xsp_approval_api_ess_izin_update (@p_id, @p_roll_code, @tipeapprove, @alasan_penolakan, @bitparam)
	essProtected.HandleFunc("/approval/izin", controllers.ESSUpdateApprovalIzin).Methods("PUT")
	// SP: xsp_approval_api_ess_cuti_getrows (@p_from_date, @p_to_date, @p_kategori, @p_dept, @p_nik, @bitparam)
	essProtected.HandleFunc("/approval/cuti", controllers.ESSGetApprovalCuti).Methods("GET")
	// SP: xsp_approval_api_ess_cuti_update (@p_id, @p_roll_code, @tipeapprove, @alasan_penolakan, @bitparam)
	essProtected.HandleFunc("/approval/cuti", controllers.ESSUpdateApprovalCuti).Methods("PUT")
	// SP: xsp_approval_api_ess_lembur_getrows (@p_from_date, @p_to_date, @p_dept, @p_nik, @bitparam)
	essProtected.HandleFunc("/approval/lembur", controllers.ESSGetApprovalLembur).Methods("GET")
	// SP: xsp_approval_api_ess_lembur_update (@p_id, @tipeapprove, @alasan_penolakan, @bitparam)
	essProtected.HandleFunc("/approval/lembur", controllers.ESSUpdateApprovalLembur).Methods("PUT")

	// SP: xsp_api_ess_cuti_getrows (@p_from_date, @p_to_date, @p_kategori, @p_nik, @bitparam)
	essProtected.HandleFunc("/cuti", controllers.ESSGetCuti).Methods("GET")
	// SP: xsp_api_ess_cuti_insert (@p_nikstr, @p_kategori, @p_kategori_khusus, @p_tanggal_dari, @p_tanggal_sampai, @p_reason, @p_cre_ip_address, @p_cre_by, @p_cre_date)
	essProtected.HandleFunc("/cuti", controllers.ESSCreateCuti).Methods("POST")
	// SP: xsp_api_ess_cuti_update (@p_id, @p_nikstr, @p_kategori, @p_kategori_khusus, @p_tanggal_dari, @p_tanggal_sampai, @p_reason, @p_cre_ip_address, @p_cre_by, @p_cre_date)
	essProtected.HandleFunc("/cuti", controllers.ESSUpdateCuti).Methods("PUT")
	// SP: xsp_api_ess_cuti_delete (@p_id, @bitparam)
	essProtected.HandleFunc("/cuti", controllers.ESSDeleteCuti).Methods("DELETE")
	// SP: xsp_api_ess_cuti_report_getrows (@p_nik, @p_year, @bitparam)
	essProtected.HandleFunc("/cuti/report", controllers.ESSGetCutiReport).Methods("GET")

	// SP: xsp_api_ess_lembur_getrows (@p_from_date, @p_to_date, @p_nik, @bitparam)
	essProtected.HandleFunc("/lembur", controllers.ESSGetLembur).Methods("GET")
	// SP: xsp_api_ess_lembur_insert (@p_nikstr, @p_kategori, @p_tanggal, @p_jam_dari, @p_jam_sampai, @p_reason, @p_keluar_kantor, @p_cre_ip_address, @p_cre_by, @p_cre_date, @bitparam)
	essProtected.HandleFunc("/lembur", controllers.ESSCreateLembur).Methods("POST")
	// SP: xsp_api_ess_lembur_update (@p_id, @p_nikstr, @p_kategori, @p_tanggal, @p_jam_dari, @p_jam_sampai, @p_reason, @p_cre_ip_address, @p_cre_by, @p_cre_date, @p_keluar_kantor, @bitparam)
	essProtected.HandleFunc("/lembur", controllers.ESSUpdateLembur).Methods("PUT")
	// SP: xsp_api_ess_lembur_delete (@p_id, @bitparam)
	essProtected.HandleFunc("/lembur", controllers.ESSDeleteLembur).Methods("DELETE")

	// SP: xsp_api_ess_master_holiday_getrows (@p_tahun, @bitparam)
	essProtected.HandleFunc("/master/holiday", controllers.ESSGetMasterHoliday).Methods("GET")

	// SP: xsp_api_ess_asset_item_getrows (@p_dept, @bitparam)
	essProtected.HandleFunc("/asset/item", controllers.ESSGetAssetItem).Methods("GET")

	// SP: xsp_api_ess_dinas_getrows (@p_nikstr, @p_from_date, @p_to_date, @p_status, @bitparam)
	essProtected.HandleFunc("/dinas", controllers.ESSGetDinas).Methods("GET")
	//essProtected.HandleFunc("/dinas", controllers.ESSCreateDinas).Methods("POST")
	//essProtected.HandleFunc("/dinas", controllers.ESSUpdateDinas).Methods("PUT")

	// Diskon Karyawan
	// SP: xsp_api_get_diskon_platinum (@p_nik, @p_year, @bitparam)
	essProtected.HandleFunc("/diskon-platinum", controllers.GetEmployeeDiskonPlatinum).Methods("GET")

	// Rekap
	// SP: xsp_api_ess_rekap_absensi_getrows
	essProtected.HandleFunc("/rekap/absensi", controllers.ESSRekapAbsensi).Methods("GET")
	// SP: xsp_api_ess_rekap_cuti_getrows
	essProtected.HandleFunc("/rekap/cuti", controllers.ESSRekapCuti).Methods("GET")
}

// ANDROID APP - STOCK OPNAME STORE
func RegisterEssAndroidSORoutes(router *mux.Router) {
	//Check User exists
	router.HandleFunc("/api/SO/Store/checkuser", controllers.GetUserActive).Methods("GET")
	//insert plu saat so scan
	router.HandleFunc("/api/SO/Store/scan/{code_so}/{store_id}/{tanggal_so}/{plu}/{user_id}", controllers.UploadPluscan).Methods("POST")
	//view history plu scan
	router.HandleFunc("/api/SO/Store/history", controllers.HistoryPluscan).Methods("GET")

	router.HandleFunc("/api/SO/Store/bulkscan", controllers.BulkUploadPluscan).Methods("POST")

}

func RegisterProductRoutes(router *mux.Router, redisClient *redis.Client) {

	router.HandleFunc("/api/Store/webshocket", controllers.GetdataTest).Methods("GET")
	//STORE LAST STOCK
	router.HandleFunc("/api/Store/LastStock", controllers.GetStoreLastStock).Methods("GET")
	router.HandleFunc("/api/products/{id}", controllers.GetProductById).Methods("GET")
	router.HandleFunc("/api/products", controllers.CreateProduct).Methods("POST")
	router.HandleFunc("/api/products/{id}", controllers.UpdateProduct).Methods("PUT")
	router.HandleFunc("/api/products/{id}", controllers.DeleteProduct).Methods("DELETE")

	///////////////////////////////////////////  SPACE MANAGEMENT
	router.HandleFunc("/api/spacex/spacemanagement", controllers.GetSpaceManagement).Methods("GET")
	router.HandleFunc("/api/spacex/spacemanagement", controllers.CreateSpaceManagement).Methods("POST")
	router.HandleFunc("/api/spacex/spacemanagement", controllers.UpdateSpaceManagement).Methods("PUT")
	router.HandleFunc("/api/spacex/spacemanagement", controllers.DeleteSpaceManagement).Methods("DELETE")

	///////////////////////////////////////////  KOMPOSISI IDEAL
	router.HandleFunc("/api/spacex/KomposisiIdealInfo", controllers.GetKomposisiIdealInfo).Methods("GET")
	router.HandleFunc("/api/spacex/KomposisiIdeal", controllers.GetKomposisiIdeal).Methods("GET")
	router.HandleFunc("/api/spacex/KomposisiIdeal", controllers.CreateKomposisiIdeal).Methods("POST")
	router.HandleFunc("/api/spacex/KomposisiIdeal", controllers.UpdateKomposisiIdeal).Methods("PUT")
	router.HandleFunc("/api/spacex/KomposisiIdeal", controllers.DeleteKomposisiIdeal).Methods("DELETE")

	/////////////////////////////////////////// DROP DOWN
	router.HandleFunc("/api/spacex/dropdown/luasToko", controllers.GetDropdownLuasToko).Methods("GET")
	router.HandleFunc("/api/spacex/dropdown/ClassVM", controllers.GetDropdownClassVM).Methods("GET")
	router.HandleFunc("/api/spacex/dropdown/Class", controllers.GetDropdownClass).Methods("GET")
	router.HandleFunc("/api/spacex/dropdown/AreaSalesVm", controllers.GetDropdownAreaSales).Methods("GET")
	router.HandleFunc("/api/spacex/dropdown/ClassVMSingle", controllers.GetDropdownClassVMSingle).Methods("GET")
	router.HandleFunc("/api/spacex/dropdown/BrandID", controllers.GetDropdownBrandID).Methods("GET")
	router.HandleFunc("/api/spacex/dropdown/BrandIDs", controllers.GetDropdownBrandIDs).Methods("GET")
	router.HandleFunc("/api/spacex/dropdown/StoreID", controllers.GetDropdownStoreID).Methods("GET")
	router.HandleFunc("/api/spacex/dropdown/ArticleByStore", controllers.GetDropdownArticleByStore).Methods("GET")

	///////////////////////////////////////////  AREA SALES
	router.HandleFunc("/api/spacex/AreaSales", controllers.GetAreaSales).Methods("GET")
	router.HandleFunc("/api/spacex/AreaSales", controllers.CreateAreaSales).Methods("POST")
	router.HandleFunc("/api/spacex/AreaSales", controllers.UpdateAreaSales).Methods("PUT")
	router.HandleFunc("/api/spacex/AreaSales", controllers.DeleteAreaSales).Methods("DELETE")
	/////
	///////////////////////////////////////////  GRAND OPENING
	router.HandleFunc("/api/spacex/GrandOpening", controllers.GetGrandOpening).Methods("GET")
	router.HandleFunc("/api/spacex/GrandOpening", controllers.CreateGrandOpening).Methods("POST")
	router.HandleFunc("/api/spacex/GrandOpening", controllers.UpdateGrandOpening).Methods("PUT")
	router.HandleFunc("/api/spacex/GrandOpening", controllers.DeleteGrandOpening).Methods("DELETE")
	///////////////////////////////////////////  GRAND OPENING VM
	router.HandleFunc("/api/spacex/GrandOpening/{id}", controllers.GetGrandOpeningDetail).Methods("GET")

	///////////////////////////////////////////  VM STORAGE - GRAND OPENING
	router.HandleFunc("/api/spacex/VmStorage/{luas_toko}", controllers.GetVmStorage).Methods("GET")
	router.HandleFunc("/api/spacex/VmStorage", controllers.CreateVmStorage).Methods("POST")
	router.HandleFunc("/api/spacex/VmStorage", controllers.UpdateVmStorage).Methods("PUT")
	router.HandleFunc("/api/spacex/VmStorage", controllers.DeleteVmStorage).Methods("DELETE")
	router.HandleFunc("/api/spacex/KategoriluasToko", controllers.GetKategoriLuasToko).Methods("GET")

	// /////////////////////////////////////////  MD BUYER - STORE GRAND OPENING
	router.HandleFunc("/api/spacex/MdBuyerGO/{id}/{brand}", controllers.GetMdBuyerGO).Methods("GET")
	router.HandleFunc("/api/spacex/MdBuyerExsistingStore", controllers.GetMdBuyerExsistingStore).Methods("GET")
	router.HandleFunc("/api/spacex/MdBuyerExsistingStoreByClass", controllers.GetMdBuyerExsistingStoreByclass).Methods("GET")
	router.HandleFunc("/api/spacex/MdBuyerExsistingStoreByDept", controllers.GetMdBuyerExsistingStoreByDept).Methods("GET")
	router.HandleFunc("/api/spacex/MdBuyerExsistingStoreDetailInventory", controllers.GetMdBuyerExsistingStoreDetailInventory).Methods("GET")
	router.HandleFunc("/api/spacex/MdBuyerExsistingStoreDetailInventoryDcScan", controllers.GetMdBuyerExsistingStoreDetailInventory_DC_SCAN).Methods("GET")
	router.HandleFunc("/api/spacex/MdBuyerExsistingStoreDetailInventoryDcScanbyClass", controllers.GetMdBuyerExsistingStoreDetailInventory_DC_SCAN_by_Class).Methods("GET")
	//dropdown
	router.HandleFunc("/api/spacex/dropdown/DropdownGOThemeFilter", controllers.GetDropdownGOThemeFilter).Methods("GET")
	//endDropdown
	router.HandleFunc("/api/spacex/MdBuyerExsistingStoreAgingbyBrand", controllers.GetMdBuyerExsistingBrandAging).Methods("GET")
	router.HandleFunc("/api/spacex/MdBuyerExsistingStoreAgingbyStore", controllers.GetMdBuyerExsistingStoreAging).Methods("GET")
	router.HandleFunc("/api/spacex/MdBuyerExsistingStoreAgingbyStoreClass", controllers.GetMdBuyerExsistingStoreClassAging).Methods("GET")

	/////////////////////////////////////////// IC TARGET SALES

	router.HandleFunc("/api/spacex/TargetSales", controllers.CreateTargetSales).Methods("POST")
	router.HandleFunc("/api/spacex/TargetSales", controllers.UpdateTargetSales).Methods("PUT")
	router.HandleFunc("/api/spacex/TargetSales", controllers.GetTargetSalesStore).Methods("GET")
	router.HandleFunc("/api/spacex/TargetSales/Popoup", controllers.GetTargetSalesStorePopupAnalisis).Methods("GET") //popuAdd for analisis

	//dasboard
	router.HandleFunc("/api/spacex/Dashboard/SalesChartDashboardDaily", controllers.GetSalesChartDashboardDaily).Methods("GET")
	router.HandleFunc("/api/spacex/Dashboard/SalesChartDashboardWeekly", controllers.GetSalesChartDashboardWeekly).Methods("GET")
	router.HandleFunc("/api/spacex/Dashboard/SalesChartDashboardMonthly", controllers.GetSalesChartDashboardMonthly).Methods("GET")
	router.HandleFunc("/api/spacex/Dashboard/TOrendahDashboard", controllers.GetTOrendahDashboard).Methods("GET")
	router.HandleFunc("/api/spacex/Dashboard/GetKurangBarang", controllers.GetKurangBarang).Methods("GET")
	router.HandleFunc("/api/spacex/Dashboard/GetTotalTokoGO", controllers.GetTotalTokoGO).Methods("GET")

	//MEMBER APIS V1.0-------------------------------------------------
	// AUTHORISASI/VERIVY/LOGIN/LOGOUT
	//router.HandleFunc("/api/v1.0/member/mobile/dashboard/Verify", controllers.GetVerify).Methods("POST")
	//router.HandleFunc("/api/v1.0/member/mobile/dashboard/validate", controllers.GetValidate).Methods("POST")
	//router.HandleFunc("/api/v1.0/member/mobile/dashboard/registerVerify", controllers.GetRegisterVerify).Methods("POST")
	//router.Handle("/api/v1.0/member/mobile/dashboard/login", middleware.MemberLoginRateLimit(redisClient)(http.HandlerFunc(controllers.GetLogin))).Methods("POST")
	//router.HandleFunc("/api/v1.0/member/mobile/dashboard/register", controllers.GetRegisterUser1).Methods("POST")
	//router.HandleFunc("/api/v1.0/member/mobile/dashboard/register/validate", controllers.GetRegisterValidate).Methods("POST")

	//router.HandleFunc("/api/v1.0/member/mobile/dashboard/info", controllers.GetMemberDashboardInfo1).Methods("GET")
	//router.HandleFunc("/api/v1.0/member/mobile/profile", controllers.GetMemberProfile1).Methods("GET")
	//router.HandleFunc("/api/v1.0/member/mobile/profile", controllers.GetMemberProfileUpdate1).Methods("PUT")
	//END OF MEMBER APIS V1.0-------------------------------------------

	//MEMBER APIS V2.0
	router.HandleFunc("/api/v2.0/member/activity", controllers.GetmemberActivity).Methods("GET")
	router.HandleFunc("/api/v2.0/member/GrowthActivity", controllers.GetGrowthMemberActivity).Methods("GET")
	// AUTHORISASI/VERIVY/LOGIN/LOGOUT
	router.HandleFunc("/api/v2.0/member/mobile/dashboard/Verify", controllers.GetVerify).Methods("POST")
	router.HandleFunc("/api/v2.0/member/mobile/dashboard/validate", controllers.GetValidate).Methods("POST")
	router.HandleFunc("/api/v2.0/member/mobile/dashboard/registerVerify", controllers.GetRegisterVerify).Methods("POST")
	router.Handle("/api/v2.0/member/mobile/dashboard/login", middleware.MemberLoginRateLimit(redisClient)(http.HandlerFunc(controllers.GetLogin))).Methods("POST")
	router.HandleFunc("/api/v2.0/member/mobile/dashboard/register", controllers.GetRegisterUser).Methods("POST")
	router.HandleFunc("/api/v2.0/member/mobile/dashboard/register/validate", controllers.GetRegisterValidate).Methods("POST")
	// router.HandleFunc("/api/member/mobile/dashboard/logout", controllers.GetLogout).Methods("POST")

	//MEMBER APIS MOBILE
	//----------test dengan jwt
	router.Handle("/api/v2.0/member/mobile/dashboard/infox", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMemberDashboardInfo))).Methods("GET")

	// -----------
	router.Handle("/api/v2.0/member/mobile/dashboard/info", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMemberDashboardInfo))).Methods("GET")
	router.Handle("/api/v2.0/member/mobile/dashboard/promo", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMemberDashboardPromo))).Methods("GET")
	//promo
	router.Handle("/api/v2.0/member/mobile/promo/list", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMemberPromoList))).Methods("GET")
	router.Handle("/api/v2.0/member/mobile/promo/detail", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMemberPromoDetail))).Methods("GET")
	//location
	router.Handle("/api/v2.0/member/mobile/location/list", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetStoreLocationList))).Methods("GET")
	router.Handle("/api/v2.0/member/mobile/location/detail", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetStoreLocationDetail))).Methods("GET")
	//profile
	router.Handle("/api/v2.0/member/mobile/profile", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMemberProfile))).Methods("GET")
	router.Handle("/api/v2.0/member/mobile/profile/validate", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMemberProfileUpdateValidate))).Methods("PUT")
	router.Handle("/api/v2.0/member/mobile/profile", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMemberProfileUpdate))).Methods("PUT")
	router.Handle("/api/v2.0/member/mobile/profile/auth/1", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMemberAuthPinUpdate))).Methods("PUT")
	router.Handle("/api/v2.0/member/mobile/profile/auth/2", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMemberAuthPassUpdate))).Methods("PUT")
	router.Handle("/api/v2.0/member/mobile/profile/auth/forgot", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMemberAuthForgotPass))).Methods("PUT")
	//transaction
	router.Handle("/api/v2.0/member/mobile/transaction/history", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMemberTransactionHistory))).Methods("GET")
	//voucher
	router.Handle("/api/v2.0/member/mobile/voucher/redeem", middleware.JWTMiddleware(middleware.MemberVoucherRateLimit(redisClient)(http.HandlerFunc(controllers.CreateMemberVoucher)))).Methods("POST")
	//router.Handle("/api/v2.0/member/mobile/voucher/redeem/custom", middleware.JWTMiddleware(middleware.MemberVoucherCustomRateLimit(redisClient)(http.HandlerFunc(controllers.CreateMemberVoucherCustom)))).Methods("POST")
	router.Handle("/api/v2.0/member/mobile/voucher/detail", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMemberVoucherDetail))).Methods("GET")
	router.Handle("/api/v2.0/member/mobile/voucher", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMemberVoucherList))).Methods("GET")
	router.Handle("/api/v2.0/member/mobile/voucher/lucky", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMemberVoucherLuckyList))).Methods("GET")
	router.Handle("/api/v2.0/member/mobile/voucher/history", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMemberVoucherTransactionHistoryList))).Methods("GET")
	router.Handle("/api/v2.0/member/mobile/voucher/tukar", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMemberVoucherTukarList))).Methods("GET")
	router.Handle("/api/v2.0/member/mobile/voucher/tukar/redeem", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMemberVoucherTukarRedeemList))).Methods("GET")
	router.Handle("/api/v2.0/member/mobile/voucher/tukar/luckydraw", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMemberVoucherTukarLuckyRedeemList))).Methods("GET")
	router.Handle("/api/v2.0/member/mobile/voucher", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMemberVoucherList))).Methods("GET")
	//GIFT

	//REWARD
	router.Handle("/api/v2.0/member/mobile/reward", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMemberRewardList))).Methods("GET")
	//TIER
	router.Handle("/api/v2.0/member/mobile/tier/list", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMembeTierList))).Methods("GET")
	router.Handle("/api/v2.0/member/mobile/tier", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMembeTierInfo))).Methods("GET")
	router.Handle("/api/v2.0/member/mobile/point/hitory", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMembePointHistory))).Methods("GET")
	router.Handle("/api/v2.0/member/mobile/point/hitory/expired", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMembePointExpired))).Methods("GET")
	router.Handle("/api/v2.0/member/mobile/tier/hitory", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMembeTierHistory))).Methods("GET")

	//Master
	router.HandleFunc("/api/v2.0/member/mobile/provinces", controllers.GetProvincesList).Methods("GET")
	router.HandleFunc("/api/v2.0/member/mobile/cities", controllers.GetCitiesList).Methods("GET")
	router.Handle("/api/v2.0/member/mobile/contactinfo", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetContactInfo))).Methods("GET")
	router.Handle("/api/v2.0/member/mobile/faq", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetFAQInfo))).Methods("GET")
	router.Handle("/api/v2.0/member/mobile/faq/category", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetFAQCategoryInfo))).Methods("GET")
	//router.HandleFunc("/api/v2.0/member/mobile/kuya/delete", controllers.GeDeleteIDmember).Methods("POST")
	router.Handle("/api/v2.0/member/mobile/brand", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetBrandList))).Methods("GET")
	router.Handle("/api/v2.0/member/mobile/promo/category", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetPromoCategory))).Methods("GET")
	router.Handle("/api/v2.0/member/mobile/syaratKetentuan", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetSyaratKetentuan))).Methods("GET")

	//MISSION
	router.Handle("/api/v2.0/member/mobile/mission", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetMemberMission))).Methods("GET")
	router.Handle("/api/v2.0/member/mobile/mission/join", middleware.JWTMiddleware(middleware.MemberMissionJoinRateLimit(redisClient)(http.HandlerFunc(controllers.MemberMissionJoin)))).Methods("POST")
	router.Handle("/api/v2.0/member/mobile/mission/milestone/claim", middleware.JWTMiddleware(http.HandlerFunc(controllers.MemberMissionMilestoneClaim))).Methods("POST")

	//PUSH NOTIFICATION EXPO
	router.HandleFunc("/api/member/mobile/token/notification", controllers.CreateTokenNotification).Methods("POST")

	//NEW WEB STORE
	//Dashboard API
	//-----------Total Transactions //Total Sales //Total Offline Sales  //Total Online Sales //Last Stock Info
	router.HandleFunc("/v1.0/store/dashboard/sales", controllers.GetStoraDashboardSales).Methods("GET")
	router.HandleFunc("/v1.0/store/dashboard/salesOverviewChart", controllers.GetStoraDashboardSalesChart).Methods("GET")
	//--------List Transaction
	router.HandleFunc("/v1.0/store/dashboard/recentTrasaction", controllers.GetStoraDashboardRecentTransaction).Methods("GET")
	//--------List STIN, List Reimbust kas, Info Setoran Harian
	router.HandleFunc("/v1.0/store/dashboard/taskOverview", controllers.GetStoraDashboardTaskOverview).Methods("GET")
	//--------SALES
	//-------------DCR
	router.HandleFunc("/v1.0/store/sales/dcr", controllers.GetStoreSalesDcr).Methods("GET")
	//------------SALES DETAIL
	router.HandleFunc("/v1.0/store/sales/detail", controllers.GetStoreSalesDetail).Methods("GET")
	router.HandleFunc("/v1.0/store/sales/detail/total", controllers.GetStoreSalesTotal).Methods("GET")
	router.HandleFunc("/v1.0/store/sales/detail/item", controllers.GetStoreSalesDetailItem).Methods("GET")
	router.HandleFunc("/v1.0/store/sales/detail/payment", controllers.GetStoreSalesDetailPayment).Methods("GET")
	//------------OPS SALES
	router.HandleFunc("/v1.0/store/sales/iland", controllers.GetStoreSalesByIland).Methods("GET")
	router.HandleFunc("/v1.0/store/sales/total", controllers.GetStoreTotalSales).Methods("GET")
	// ------------- TURN OVER
	router.HandleFunc("/v1.0/store/sales/to", controllers.GetStoreTO).Methods("GET")
	router.HandleFunc("/v1.0/store/sales/to/estimate/detail", controllers.GetStoreTOEstimateDetail).Methods("GET")
	router.HandleFunc("/v1.0/store/sales/to/estimate", controllers.GetStoreTOEstimate).Methods("POST")
	router.HandleFunc("/v1.0/store/sales/to/estimateNext", controllers.GetStoreTOEstimateNext).Methods("POST")
	// --------send OTP
	// router.HandleFunc("/send-otp", controllers.SendOTP).Methods("POST")
	// --------send EMAIL OTP
	router.HandleFunc("/send-mail-otp", controllers.GetEmailOTP).Methods("POST")
	router.HandleFunc("/send-mail-otp-validasi", controllers.GetEmailOTPValidasi).Methods("POST")
	router.HandleFunc("/send-mail-otp-validasi-verify", controllers.GetEmailOTPValidasiVerify).Methods("POST")
	router.HandleFunc("/send-mail-otp-verify", controllers.GetEmailOTPVerify).Methods("POST")
	router.HandleFunc("/send-wa-otp-verify", controllers.GetWAOTPVerify).Methods("POST") //generate token
	router.HandleFunc("/send-wa-otp-forgot-password", controllers.GetSendOTPForgotPassword).Methods("POST")
	router.HandleFunc("/send-email-otp-forgot-password", controllers.GetSendOTPEamilForgotPassword).Methods("POST")
	router.HandleFunc("/send-wa-otp-forgot-password-verify", controllers.GetSendOTPForgotPasswordVerify).Methods("POST")
	// --CHANGE PHONE NUMBER

	router.Handle("/api/v2.0/member/mobile/change-p/send-otp", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetVerify_new_Phone))).Methods("POST")
	router.Handle("/api/v2.0/member/mobile/change-p/verify", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetVerify_new_Phone_verify))).Methods("POST")
	router.Handle("/api/v2.0/member/mobile/change-p/send-otp-v2", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetVerify_new_Phone_ver2))).Methods("POST")
	router.Handle("/api/v2.0/member/mobile/change-p/verify-v2", middleware.JWTMiddleware(http.HandlerFunc(controllers.GetVerify_new_Phone_verify_ver2))).Methods("POST")

	// ----------POS MODULE-------------------
	router.HandleFunc("/pos/send-otp", controllers.GetVerify_MEMBER_IN_POS).Methods("POST")
	router.HandleFunc("/pos/send-otp/verify", controllers.GetVerify_MEMBER_IN_POS_verify).Methods("POST")
	router.HandleFunc("/pos/member/redeem", controllers.CreateMemberVoucher_IN_POS).Methods("POST")
	// ----------------AMS WEB ---------------------

	router.HandleFunc("/web/send-email-otp", controllers.Web_mail_OTP).Methods("POST")
	// --------------
	router.HandleFunc("/send-mail-ereceipt", controllers.GetEreceipt).Methods("POST")
	router.HandleFunc("/birthday-mail", controllers.GetEmailBirthday).Methods("POST")
	//--------------send email Notification Pengiriman barang/ asset

	router.HandleFunc("/mutasi/notification", controllers.GetEamilMutasiNotification).Methods("POST")

	//-------------EXTENSION BANK TO FIN
	router.HandleFunc("/v1.0/piwpiw/extention", controllers.GetDataBankTransfer).Methods("GET")

	//----------------MEMBER ECOMMERCE WEB------------------------------

	router.HandleFunc("/api/v2.0/member/wb/promo/list", controllers.GetMemberEcommercePromoList).Methods("GET")
	router.HandleFunc("/api/v2.0/member/wb/transaction/history", controllers.GetMemberTransactionEcommerceHistory).Methods("GET")

	//----------------CATALOG -------------------------------------------
	router.Handle(
		"/api/v2.0/catalog/wb/stock",
		middleware.CatalogStockRateLimit(redisClient)(http.HandlerFunc(controllers.GetCatalogStock)),
	).Methods("GET")
	router.HandleFunc("/api/v2.0/catalog/wb/store", controllers.GetCatalogStore).Methods("GET")
}

func RegisterRbcaRoutes(router *mux.Router) {
	//----------------RBCA / RBAC------------------
	router.HandleFunc("/api/v1/auth/login", controllers.RbcaAuthLogin).Methods("POST")

	rbcaProtected := router.PathPrefix("/api/v1").Subrouter()
	rbcaProtected.Use(middleware.RbcaJWTMiddleware)
	rbcaProtected.Use(controllers.RbcaBodyParser)

	// Branch
	rbcaProtected.HandleFunc("/rbac/branches", controllers.CreateRbacBranch).Methods("POST")
	rbcaProtected.HandleFunc("/rbac/branches/{branch_id}", controllers.UpdateRbacBranch).Methods("PUT")
	rbcaProtected.HandleFunc("/rbac/branches/{branch_id}", controllers.DeleteRbacBranch).Methods("DELETE")
	rbcaProtected.HandleFunc("/rbac/branches", controllers.GetRbacBranches).Methods("GET")
	rbcaProtected.HandleFunc("/rbac/branches/{branch_id}", controllers.GetRbacBranchByID).Methods("GET")

	// Store
	rbcaProtected.HandleFunc("/rbac/stores", controllers.CreateRbacStore).Methods("POST")
	rbcaProtected.HandleFunc("/rbac/stores/{store_id}", controllers.UpdateRbacStore).Methods("PUT")
	rbcaProtected.HandleFunc("/rbac/stores/{store_id}", controllers.DeleteRbacStore).Methods("DELETE")
	rbcaProtected.HandleFunc("/rbac/stores", controllers.GetRbacStores).Methods("GET")
	rbcaProtected.HandleFunc("/rbac/stores/{store_id}", controllers.GetRbacStoreByID).Methods("GET")

	// Employee
	rbcaProtected.HandleFunc("/rbac/employees", controllers.CreateRbacEmployee).Methods("POST")
	rbcaProtected.HandleFunc("/rbac/employees/{nik}/reset-password", controllers.ResetRbacEmployeePassword).Methods("POST")
	rbcaProtected.HandleFunc("/rbac/employees/{nik}", controllers.UpdateRbacEmployee).Methods("PUT")
	rbcaProtected.HandleFunc("/rbac/employees/{nik}", controllers.DeleteRbacEmployee).Methods("DELETE")
	rbcaProtected.HandleFunc("/rbac/employees", controllers.GetRbacEmployees).Methods("GET")
	rbcaProtected.HandleFunc("/rbac/employees/{nik}", controllers.GetRbacEmployeeByNik).Methods("GET")

	// Role
	rbcaProtected.HandleFunc("/rbac/roles", controllers.CreateRbacRole).Methods("POST")
	rbcaProtected.HandleFunc("/rbac/roles/{role_code}", controllers.UpdateRbacRole).Methods("PUT")
	rbcaProtected.HandleFunc("/rbac/roles/{role_code}", controllers.DeleteRbacRole).Methods("DELETE")
	rbcaProtected.HandleFunc("/rbac/roles", controllers.GetRbacRoles).Methods("GET")

	// Module
	rbcaProtected.HandleFunc("/rbac/modules", controllers.CreateRbacModule).Methods("POST")
	rbcaProtected.HandleFunc("/rbac/modules/{module_code}", controllers.UpdateRbacModule).Methods("PUT")
	rbcaProtected.HandleFunc("/rbac/modules/{module_code}", controllers.DeleteRbacModule).Methods("DELETE")
	rbcaProtected.HandleFunc("/rbac/modules", controllers.GetRbacModules).Methods("GET")

	// Permission
	rbcaProtected.HandleFunc("/rbac/permissions", controllers.CreateRbacPermission).Methods("POST")
	rbcaProtected.HandleFunc("/rbac/permissions/{permission_code}", controllers.UpdateRbacPermission).Methods("PUT")
	rbcaProtected.HandleFunc("/rbac/permissions/{permission_code}", controllers.DeleteRbacPermission).Methods("DELETE")
	rbcaProtected.HandleFunc("/rbac/permissions", controllers.GetRbacPermissions).Methods("GET")

	// Role Permission
	rbcaProtected.HandleFunc("/rbac/role-permissions", controllers.SaveRbacRolePermission).Methods("POST")
	rbcaProtected.HandleFunc("/rbac/role-permissions", controllers.DeleteRbacRolePermission).Methods("DELETE")
	rbcaProtected.HandleFunc("/rbac/role-permissions", controllers.GetRbacRolePermissions).Methods("GET")

	// User Role
	rbcaProtected.HandleFunc("/rbac/user-roles", controllers.CreateRbacUserRole).Methods("POST")
	rbcaProtected.HandleFunc("/rbac/user-roles/{user_role_id}", controllers.UpdateRbacUserRole).Methods("PUT")
	rbcaProtected.HandleFunc("/rbac/user-roles/{user_role_id}", controllers.DeleteRbacUserRole).Methods("DELETE")
	rbcaProtected.HandleFunc("/rbac/user-roles", controllers.GetRbacUserRoles).Methods("GET")

	// Area Store
	rbcaProtected.HandleFunc("/rbac/area-stores", controllers.CreateRbacAreaStore).Methods("POST")
	rbcaProtected.HandleFunc("/rbac/area-stores", controllers.DeleteRbacAreaStore).Methods("DELETE")
	rbcaProtected.HandleFunc("/rbac/area-stores", controllers.GetRbacAreaStores).Methods("GET")

	// Access, Menu, Scope
	rbcaProtected.HandleFunc("/rbac/access-check", controllers.RbacAccessCheck).Methods("POST")
	rbcaProtected.HandleFunc("/rbac/users/{nik}/menu", controllers.GetRbacUserMenu).Methods("GET")
	rbcaProtected.HandleFunc("/rbac/users/{nik}/store-scope", controllers.GetRbacUserStoreScope).Methods("GET")
	rbcaProtected.HandleFunc("/rbac/effective-access", controllers.GetRbacEffectiveAccess).Methods("GET")

	// Dropbox file storage
	rbcaProtected.HandleFunc("/files/upload", controllers.UploadDropboxFile).Methods("POST")
	rbcaProtected.HandleFunc("/files/temporary-link", controllers.GetDropboxTemporaryLink).Methods("GET")
}

func RegisterHrdRoutes(router *mux.Router) {
	hrd := router.PathPrefix("/api/v1").Subrouter()
	hrd.Use(middleware.RbcaJWTMiddleware)
	hrd.Use(controllers.RbcaBodyParser)

	// Shared lookups (brand/store/dept/jabatan/...)
	hrd.HandleFunc("/hrd/lookups/{type}", controllers.HrdLookupHandler).Methods("GET")
	hrd.HandleFunc("/hrd/dashboard/summary", controllers.HrdDashboardSummary).Methods("GET")

	// ABS
	controllers.RegisterHrdEntityRoutes(hrd, "abs/personel", "personel", true)
	controllers.RegisterHrdEntityRoutes(hrd, "abs/personel-kontrak", "personel_kontrak", true)
	controllers.RegisterHrdEntityRoutes(hrd, "abs/personel-status", "personel_status", true)
	// last jabatan for add-prefill (must register before /{id})
	hrd.HandleFunc("/hrd/abs/personel-promosi/last/{id}", controllers.HrdPromosiLastGet).Methods("GET")
	controllers.RegisterHrdEntityRoutes(hrd, "abs/personel-promosi", "personel_promosi", true)
	controllers.RegisterHrdEntityRoutes(hrd, "abs/personel-mutasi", "personel_mutasi", true)
	// current penempatan (tblpegawaipenempatan) — not mutasi history
	hrd.HandleFunc("/hrd/abs/personel-penempatan/{id}", controllers.HrdPenempatanGet).Methods("GET")
	controllers.RegisterHrdEntityRoutes(hrd, "abs/personel-resign", "personel_resign", true)

	// Employee info — form tabs (get/update by pegawai_id)
	controllers.RegisterHrdFormRoutes(hrd, "abs/personel-alamat", "personel_alamat")
	controllers.RegisterHrdFormRoutes(hrd, "abs/personel-kesehatan", "personel_kesehatan")
	controllers.RegisterHrdFormRoutes(hrd, "abs/personel-bank", "personel_bank")
	controllers.RegisterHrdFormRoutes(hrd, "abs/personel-sipil", "personel_sipil")
	controllers.RegisterHrdFormRoutes(hrd, "abs/personel-pendidikan-terakhir", "personel_pendidikan_terakhir")
	controllers.RegisterHrdFormRoutes(hrd, "abs/personel-kondisi-kerja", "personel_kondisi_kerja")
	controllers.RegisterHrdFormRoutes(hrd, "abs/personel-aktifitas-form", "personel_aktifitas_form")
	controllers.RegisterHrdFormRoutes(hrd, "abs/personel-upload", "personel_upload")

	// Employee info — child grids
	controllers.RegisterHrdEntityRoutes(hrd, "abs/personel-keluarga-inti", "personel_keluarga_inti", true)
	controllers.RegisterHrdEntityRoutes(hrd, "abs/personel-keluarga-kandung", "personel_keluarga_kandung", true)
	controllers.RegisterHrdEntityRoutes(hrd, "abs/personel-pendidikan-formal", "personel_pendidikan_formal", true)
	controllers.RegisterHrdEntityRoutes(hrd, "abs/personel-pendidikan-nonformal", "personel_pendidikan_nonformal", true)
	controllers.RegisterHrdEntityRoutes(hrd, "abs/personel-bahasa", "personel_bahasa", true)
	controllers.RegisterHrdEntityRoutes(hrd, "abs/personel-keahlian", "personel_keahlian", true)
	controllers.RegisterHrdEntityRoutes(hrd, "abs/personel-pengalaman", "personel_pengalaman", true)
	controllers.RegisterHrdEntityRoutes(hrd, "abs/personel-organisasi", "personel_organisasi", true)
	controllers.RegisterHrdEntityRoutes(hrd, "abs/online-attendance", "absen_list", false)
	controllers.RegisterHrdEntityRoutes(hrd, "abs/all-attendance", "all_attendance", false)
	hrd.HandleFunc("/hrd/abs/generate-store", controllers.HrdAbsenGenerateStore).Methods("POST")
	hrd.HandleFunc("/hrd/abs/generate-nasional", controllers.HrdAbsenGenerateNasional).Methods("POST")

	// PAR ops
	controllers.RegisterHrdEntityRoutes(hrd, "par/izin", "izin", true)
	controllers.RegisterHrdEntityRoutes(hrd, "par/cuti", "cuti", true)
	controllers.RegisterHrdEntityRoutes(hrd, "par/sakit", "sakit", true)
	controllers.RegisterHrdEntityRoutes(hrd, "par/overtime", "overtime", true)
	hrd.HandleFunc("/hrd/par/overtime/approve", controllers.HrdOvertimeApprove).Methods("POST")
	controllers.RegisterHrdEntityRoutes(hrd, "par/alfa", "alfa", false)
	controllers.RegisterHrdEntityRoutes(hrd, "par/dinas", "dinas", true)
	controllers.RegisterHrdEntityRoutes(hrd, "par/adhoc", "adhoc", true)
	controllers.RegisterHrdEntityRoutes(hrd, "par/holiday", "holiday", true)
	controllers.RegisterHrdEntityRoutes(hrd, "par/overtime-amount", "overtime_amount", true)
	controllers.RegisterHrdEntityRoutes(hrd, "par/policy", "policy", true)
	controllers.RegisterHrdEntityRoutes(hrd, "par/perusahaan", "master_perusahaan", true)
	controllers.RegisterHrdEntityRoutes(hrd, "par/cabang", "master_cabang", true)
	hrd.HandleFunc("/hrd/par/cabang/status", controllers.HrdCabangStatusProcess).Methods("POST")
	controllers.RegisterHrdEntityRoutes(hrd, "par/divisi", "master_divisi", true)
	controllers.RegisterHrdEntityRoutes(hrd, "par/departemen", "master_departemen", true)
	controllers.RegisterHrdEntityRoutes(hrd, "par/golongan", "master_golongan", true)
	controllers.RegisterHrdEntityRoutes(hrd, "par/pangkat", "master_pangkat", true)
	controllers.RegisterHrdEntityRoutes(hrd, "par/jabatan", "master_jabatan", true)
	controllers.RegisterHrdEntityRoutes(hrd, "par/sm-dept", "sm_dept", true)
	controllers.RegisterHrdEntityRoutes(hrd, "par/sm-dept-detail", "sm_dept_detail", true)
	hrd.HandleFunc("/hrd/par/eom", controllers.HrdEomProcess).Methods("POST")

	// RPT
	controllers.RegisterHrdEntityRoutes(hrd, "rpt/absen-total", "absen_report_total", false)
	hrd.HandleFunc("/hrd/rpt/absen-nasional", controllers.HrdAbsenNasionalList).Methods("GET")
	hrd.HandleFunc("/hrd/rpt/absen-nasional/detail", controllers.HrdAbsenNasionalDetail).Methods("GET")
	controllers.RegisterHrdEntityRoutes(hrd, "rpt/absen-wfh", "absen_wfh", false)
	hrd.HandleFunc("/hrd/rpt/detail-kehadiran", controllers.HrdDetailKehadiranList).Methods("GET")
	hrd.HandleFunc("/hrd/rpt/detail-kehadiran/absensi-info", controllers.HrdDetailKehadiranAbsensiInfo).Methods("GET")
	hrd.HandleFunc("/hrd/rpt/detail-kehadiran/akhir", controllers.HrdDetailKehadiranAkhirUpdate).Methods("POST")
	controllers.RegisterHrdEntityRoutes(hrd, "rpt/export-employee", "export_employee", false)
	controllers.RegisterHrdEntityRoutes(hrd, "rpt/cuti", "cuti_report", false)
	controllers.RegisterHrdEntityRoutes(hrd, "rpt/lembur", "lembur_report", false)
	controllers.RegisterHrdEntityRoutes(hrd, "rpt/slip-gaji", "slip_gaji", false)
	controllers.RegisterHrdEntityRoutes(hrd, "rpt/kpi", "kpi", false)

	// CAB
	controllers.RegisterHrdEntityRoutes(hrd, "cab/variable", "payroll_variable", true)
	controllers.RegisterHrdEntityRoutes(hrd, "cab/formula", "payroll_formula", true)
	controllers.RegisterHrdEntityRoutes(hrd, "cab/benefit", "payroll_benefit", true)
	controllers.RegisterHrdEntityRoutes(hrd, "cab/deduction", "payroll_deduction", true)
	controllers.RegisterHrdEntityRoutes(hrd, "cab/salary-entry", "salary_entry", false)
	controllers.RegisterHrdEntityRoutes(hrd, "cab/salary-inquiry", "salary_inquiry", false)
	controllers.RegisterHrdEntityRoutes(hrd, "cab/salary-report", "salary_report", false)
	controllers.RegisterHrdEntityRoutes(hrd, "cab/thr", "thr", false)
	controllers.RegisterHrdEntityRoutes(hrd, "cab/payment-request", "payment_request", true)
	hrd.HandleFunc("/hrd/cab/monthly-process", controllers.HrdMonthlyPayrollProcess).Methods("POST")
}

func RegisterRegionalRoutes(router *mux.Router) {
	reg := router.PathPrefix("/api/v1").Subrouter()
	reg.Use(middleware.RbcaJWTMiddleware)
	reg.Use(controllers.RbcaBodyParser)
	// DigitalSales (/dgs/mp/*) — role-guarded inside each handler (DIGITAL_SALES / SUPERADMIN)
	controllers.RegisterDigitalSalesRoutes(reg)
	reg.HandleFunc("/regional/lookups/{type}", controllers.RegionalLookupHandler).Methods("GET")
	reg.HandleFunc("/regional/dashboard/summary", controllers.RegionalDashboardSummary).Methods("GET")
	reg.HandleFunc("/regional/dashboard/stream", controllers.RegionalDashboardStream).Methods("GET")
	// Legacy Reg_Tot_Sales.aspx → same SP as /v1.0/store/sales/total (JWT, no client token)
	reg.HandleFunc("/regional/mobile/total-sales", controllers.RegionalTotalSales).Methods("GET")
	controllers.RegisterRegionalEntityRoutes(reg, "absen/list", "absen_list", false)
	controllers.RegisterRegionalEntityRoutes(reg, "slip/dcr", "slip_dcr", false)
	controllers.RegisterRegionalEntityRoutes(reg, "office/cek-setoran", "cek_setoran", false)
	// AR List stub CRUD kept off; view-only custom endpoints below
	controllers.RegisterRegionalEntityRoutes(reg, "mp/ar-list", "ar_list", false)
	reg.HandleFunc("/regional/mp/ar-list/by-store", controllers.RegMpArListByStoreHandler).Methods("GET")
	reg.HandleFunc("/regional/mp/ar-list/total", controllers.RegMpArListTotalHandler).Methods("GET")
	reg.HandleFunc("/regional/mp/ar-list/detail-realisasi", controllers.RegMpArListDetailRealisasiHandler).Methods("GET")
	reg.HandleFunc("/regional/mp/ar-list/plu-summary", controllers.RegMpArListPluSummaryHandler).Methods("GET")
	reg.HandleFunc("/regional/mp/ar-list/transaksi-detail", controllers.RegMpArListTransaksiDetailHandler).Methods("GET")
	reg.HandleFunc("/regional/mp/ar-list/{id}/info", controllers.RegMpArListDetailHandler).Methods("GET")
	// AR Realisasi + MP Retur: view-only (no CRUD)
	controllers.RegisterRegionalEntityRoutes(reg, "mp/ar-realisasi", "ar_realisasi", false)
	reg.HandleFunc("/regional/mp/ar-realisasi/list", controllers.RegMpArRealisasiListHandler).Methods("GET")
	controllers.RegisterRegionalEntityRoutes(reg, "mp/retur", "mp_retur", false)
	reg.HandleFunc("/regional/mp/retur/list", controllers.RegMpReturListHandler).Methods("GET")
	reg.HandleFunc("/regional/mp/retur/badge", controllers.RegMpReturBadgeHandler).Methods("GET")
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/sales/sales-article", "rpt_sales_article", false)
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/sales/sales-island", "rpt_sales_island", false)
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/sales/gross-margin", "rpt_gross_margin", false)
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/sales/daily-sales", "rpt_daily_sales", false)
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/sales/dcr", "rpt_dcr", false)
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/sales/sales-detail", "rpt_sales_detail", false)
	// Drill-down modal (parity seles_detail_info.aspx) — GET /regional/rpt/sales/sales-detail/{id}/info
	reg.HandleFunc("/regional/rpt/sales/sales-detail/{id}/info",
		controllers.RegSalesDetailInfoHandler).Methods("GET")
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/sales/payment-detail", "rpt_payment_detail", false)
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/sales/ar-detail", "rpt_ar_detail", false)
	// AR Detail Summary (Rico PLU) — GET /regional/rpt/sales/ar-detail/summary
	reg.HandleFunc("/regional/rpt/sales/ar-detail/summary",
		controllers.RegArDetailSummaryHandler).Methods("GET")
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/sales/kas-kecil-report", "rpt_kas_kecil_report", false)
	// Taxi Analisa Payment — GET /regional/taxi/payment-analisa
	reg.HandleFunc("/regional/taxi/payment-analisa",
		controllers.RegTaxiPaymentAnalisaHandler).Methods("GET")
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/sales/promosi", "rpt_promosi", false)
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/sales/asbc-qty", "rpt_asbc_qty", false)
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/sales/koleksi", "rpt_koleksi", false)
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/sales/sales-konsinyasi", "rpt_sales_konsinyasi", false)
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/sales/sales-manpower", "rpt_sales_manpower", false)
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/inv/tr-st-in", "rpt_tr_st_in", false)
	// Drill-down modal (parity Rpt_Tr_St_In_Detail.aspx) — GET /regional/rpt/inv/tr-st-in/{id}/detail
	reg.HandleFunc("/regional/rpt/inv/tr-st-in/{id}/detail",
		controllers.RegTrStInDetailHandler).Methods("GET")
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/inv/outstanding", "rpt_outstanding", false)
	// Drill-down modal (parity outSstockDetail.aspx) — GET /regional/rpt/inv/outstanding/{id}/detail
	reg.HandleFunc("/regional/rpt/inv/outstanding/{id}/detail",
		controllers.RegOutstandingDetailHandler).Methods("GET")
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/inv/tr-st-out", "rpt_tr_st_out", false)
	// Detail + print lines (parity Rpt_Tr_St_Detail.aspx / STOUT.rpt)
	reg.HandleFunc("/regional/rpt/inv/tr-st-out/{id}/detail",
		controllers.RegTrStOutDetailHandler).Methods("GET")
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/inv/st-list", "rpt_st_list", false)
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/inv/lbpp-brand", "rpt_lbpp_brand", false)
	// Last date (parity xsp_rpt_last_tanggal_batch_getrow) — GET /regional/rpt/inv/last-stock/{id}/batch-date
	reg.HandleFunc("/regional/rpt/inv/last-stock/{id}/batch-date",
		controllers.RegLastStockBatchDateHandler).Methods("GET")
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/inv/last-stock", "rpt_last_stock", false)
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/inv/last-stock-all", "rpt_last_stock_all", false)
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/inv/daily-stock", "rpt_daily_stock", false)
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/inv/cek-mutasi", "rpt_cek_mutasi", false)
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/inv/mutasi-harian", "rpt_mutasi_harian", false)
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/inv/cek-qty0", "rpt_cek_qty0", false)
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/so/tr-so", "rpt_tr_so", false)
	// Tr So action modals (parity Rpt_Tr_So.aspx DETAIL / SELISIH / GAWANG / DETAIL GAWANG / PLU GAWANG)
	reg.HandleFunc("/regional/rpt/so/tr-so/{id}/detail", controllers.RegTrSoDetailHandler).Methods("GET")
	reg.HandleFunc("/regional/rpt/so/tr-so/{id}/selisih", controllers.RegTrSoSelisihHandler).Methods("GET")
	reg.HandleFunc("/regional/rpt/so/tr-so/{id}/gawang", controllers.RegTrSoGawangHandler).Methods("GET")
	reg.HandleFunc("/regional/rpt/so/tr-so/{id}/gawang-detail", controllers.RegTrSoGawangDetailHandler).Methods("GET")
	reg.HandleFunc("/regional/rpt/so/tr-so/{id}/gawang-plu", controllers.RegTrSoGawangPluHandler).Methods("GET")
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/so/so-diff", "rpt_so_diff", false)
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/so/so-adj", "rpt_so_adj", false)
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/so/tr-so-partial", "rpt_tr_so_partial", false)
	// Detail modal (parity Rpt_Tr_So_Partial_Detail2.aspx)
	reg.HandleFunc("/regional/rpt/so/tr-so-partial/{id}/detail",
		controllers.RegTrSoPartialDetailHandler).Methods("GET")
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/so/so-diff-partial", "rpt_so_diff_partial", false)
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/so/so-adj-partial", "rpt_so_adj_partial", false)
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/voucher/fisik", "rpt_voucher_fisik", false)
	reg.HandleFunc("/regional/rpt/voucher/fisik/{id}/detail",
		controllers.RegVoucherFisikDetailHandler).Methods("GET")
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/voucher/imlek", "rpt_voucher_imlek", false)
	reg.HandleFunc("/regional/rpt/voucher/imlek/{id}/detail",
		controllers.RegVoucherImlekDetailHandler).Methods("GET")
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/woro/rpt1", "rpt_woro1", false)
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/woro/rpt2", "rpt_woro2", false)
	/* Realtime Stock — Redis cache per store; SQL rebuild via warmer / refresh=1 */
	reg.HandleFunc("/regional/rpt/omni/realtime-stock/cache", controllers.RegRptOmniRtCacheListHandler).Methods("GET")
	reg.HandleFunc("/regional/rpt/omni/realtime-stock", controllers.RegRptOmniRtHandler).Methods("GET")
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/omni/varian-stock", "rpt_omni_varian", false)
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/omni/order-online", "rpt_omni_order", false)
	reg.HandleFunc("/regional/rpt/member/list/members", controllers.RegRptMemberListHandler).Methods("GET")
	reg.HandleFunc("/regional/rpt/member/list/badge", controllers.RegRptMemberBadgeHandler).Methods("GET")
	reg.HandleFunc("/regional/rpt/member/list/location", controllers.RegRptMemberLocationHandler).Methods("GET")
	reg.HandleFunc("/regional/rpt/member/list/birthday", controllers.RegRptMemberBirthdayHandler).Methods("GET")
	reg.HandleFunc("/regional/rpt/member/list/provinsi", controllers.RegRptMemberProvinsiHandler).Methods("GET")
	reg.HandleFunc("/regional/rpt/member/list/kota", controllers.RegRptMemberKotaHandler).Methods("GET")
	controllers.RegisterRegionalEntityRoutes(reg, "rpt/member/list", "rpt_member", false)
	/* Member Info — drill-down from list (?mem=); menu item hidden in RBAC */
	reg.HandleFunc("/regional/rpt/member/info/profile", controllers.RegRptMemberInfoProfileHandler).Methods("GET")
	reg.HandleFunc("/regional/rpt/member/info/points", controllers.RegRptMemberInfoPointsHandler).Methods("GET")
	reg.HandleFunc("/regional/rpt/member/info/tx", controllers.RegRptMemberInfoTxHandler).Methods("GET")
	reg.HandleFunc("/regional/rpt/member/info/chart-freq", controllers.RegRptMemberInfoChartFreqHandler).Methods("GET")
	reg.HandleFunc("/regional/rpt/member/info/chart-brand", controllers.RegRptMemberInfoChartBrandHandler).Methods("GET")
	reg.HandleFunc("/regional/rpt/member/info/{id}", controllers.RegRptMemberInfoUpdateHandler).Methods("PUT")
	reg.HandleFunc("/regional/rpt/member/info", controllers.RegRptMemberInfoUpdateHandler).Methods("PUT")
	/* Analist → Dashboard → Analisa GMROI (manual sync from Google Sheet) */
	reg.HandleFunc("/regional/analist/gmroi/sync", controllers.RegAnalistGmroiSyncHandler).Methods("GET")
	/* Group Head — literal paths before {id} CRUD */
	reg.HandleFunc("/regional/util/group-head/users", controllers.RegGroupHeadUsersHandler).Methods("GET")
	reg.HandleFunc("/regional/util/group-head/sc-options", controllers.RegGroupHeadScOptionsHandler).Methods("GET")
	reg.HandleFunc("/regional/util/group-head/store-detail/{id}", controllers.RegGroupHeadDeleteStoreHandler).Methods("DELETE")
	reg.HandleFunc("/regional/util/group-head/sc-detail/{id}", controllers.RegGroupHeadScDeleteHandler).Methods("DELETE")
	controllers.RegisterRegionalEntityRoutes(reg, "util/group-head", "group_head", true)
	reg.HandleFunc("/regional/util/group-head/{id}/stores", controllers.RegGroupHeadStoresHandler).Methods("GET")
	reg.HandleFunc("/regional/util/group-head/{id}/stores", controllers.RegGroupHeadAddStoreHandler).Methods("POST")
	reg.HandleFunc("/regional/util/group-head/{id}/sc", controllers.RegGroupHeadScListHandler).Methods("GET")
	reg.HandleFunc("/regional/util/group-head/{id}/sc", controllers.RegGroupHeadScAddHandler).Methods("POST")
	controllers.RegisterRegionalEntityRoutes(reg, "util/store-list", "store_list", true)
	controllers.RegisterRegionalEntityRoutes(reg, "util/print-outstanding", "print_outstanding", false)
	controllers.RegisterRegionalEntityRoutes(reg, "util/print-ssr", "print_ssr", false)
	controllers.RegisterRegionalEntityRoutes(reg, "util/pass-so", "pass_so", true)
	reg.HandleFunc("/regional/util/pass-so/{id}/stores", controllers.RegPassSoStoresHandler).Methods("GET")
	reg.HandleFunc("/regional/util/pass-so/{id}/stores", controllers.RegPassSoAddStoreHandler).Methods("POST")
	reg.HandleFunc("/regional/util/pass-so/store-detail/{id}", controllers.RegPassSoDeleteStoreHandler).Methods("DELETE")
}

func RegisterMarcommRoutes(router *mux.Router) {
	mc := router.PathPrefix("/api/v1").Subrouter()
	mc.Use(middleware.RbcaJWTMiddleware)
	mc.Use(controllers.RbcaBodyParser)

	mc.HandleFunc("/marcomm/export-data-member", controllers.MarcommExportDataMember).Methods("GET")
	mc.HandleFunc("/marcomm/export-data-member/meta", controllers.MarcommExportDataMemberMeta).Methods("GET")

	// Reports
	mc.HandleFunc("/marcomm/report/gift", controllers.MarcommReportGift).Methods("GET")
	mc.HandleFunc("/marcomm/report/gift/{id}/detail", controllers.MarcommReportGiftDetail).Methods("GET")
	mc.HandleFunc("/marcomm/report/redemption", controllers.MarcommReportRedemption).Methods("GET")
	mc.HandleFunc("/marcomm/report/birthday-voucher", controllers.MarcommReportBirthdayVoucher).Methods("GET")
	mc.HandleFunc("/marcomm/report/voucher-new-member", controllers.MarcommReportVoucherNewMember).Methods("GET")

	// Member CMS
	mc.HandleFunc("/marcomm/member/transactions", controllers.MarcommMemberTransactions).Methods("GET")
	mc.HandleFunc("/marcomm/member/rpt", controllers.MarcommMemberRpt).Methods("GET")
	mc.HandleFunc("/marcomm/member/transactions/badge", controllers.MarcommMemberTransactionsBadge).Methods("GET")
	mc.HandleFunc("/marcomm/promo", controllers.MarcommPromoList).Methods("GET")
	mc.HandleFunc("/marcomm/promo", controllers.MarcommPromoCreate).Methods("POST")
	mc.HandleFunc("/marcomm/promo/{id}", controllers.MarcommPromoGet).Methods("GET")
	mc.HandleFunc("/marcomm/promo/{id}", controllers.MarcommPromoUpdate).Methods("PUT")
	mc.HandleFunc("/marcomm/promo/{id}", controllers.MarcommPromoDelete).Methods("DELETE")
	mc.HandleFunc("/marcomm/app-vouchers", controllers.MarcommAppVouchers).Methods("GET")
	mc.HandleFunc("/marcomm/app-vouchers", controllers.MarcommAppVoucherCreate).Methods("POST")
	mc.HandleFunc("/marcomm/app-vouchers/{id}", controllers.MarcommAppVoucherGet).Methods("GET")
	mc.HandleFunc("/marcomm/app-vouchers/{id}", controllers.MarcommAppVoucherUpdate).Methods("PUT")
	mc.HandleFunc("/marcomm/app-vouchers/{id}", controllers.MarcommAppVoucherDelete).Methods("DELETE")
	mc.HandleFunc("/marcomm/gifts", controllers.MarcommGifts).Methods("GET")
	mc.HandleFunc("/marcomm/gifts", controllers.MarcommGiftCreate).Methods("POST")
	mc.HandleFunc("/marcomm/gifts/temp-members", controllers.MarcommGiftTempMembers).Methods("POST")
	mc.HandleFunc("/marcomm/gifts/lookups/categories", controllers.MarcommGiftCategories).Methods("GET")
	mc.HandleFunc("/marcomm/gifts/lookups/brands", controllers.MarcommGiftBrands).Methods("GET")
	mc.HandleFunc("/marcomm/gifts/lookups/stores", controllers.MarcommGiftStores).Methods("GET")
	mc.HandleFunc("/marcomm/gifts/{id}", controllers.MarcommGiftGet).Methods("GET")
	mc.HandleFunc("/marcomm/gifts/{id}", controllers.MarcommGiftUpdate).Methods("PUT")
	mc.HandleFunc("/marcomm/gifts/{id}/details", controllers.MarcommGiftDetails).Methods("GET")
	mc.HandleFunc("/marcomm/missions", controllers.MarcommMissions).Methods("GET")
	mc.HandleFunc("/marcomm/missions", controllers.MarcommMissionCreate).Methods("POST")
	mc.HandleFunc("/marcomm/missions/{id}", controllers.MarcommMissionGet).Methods("GET")
	mc.HandleFunc("/marcomm/missions/{id}", controllers.MarcommMissionUpdate).Methods("PUT")
	mc.HandleFunc("/marcomm/missions/{id}/milestones", controllers.MarcommMissionMilestones).Methods("GET")
	mc.HandleFunc("/marcomm/missions/{id}/milestones", controllers.MarcommMissionMilestoneCreate).Methods("POST")
	mc.HandleFunc("/marcomm/missions/{id}/milestones/{mid}", controllers.MarcommMissionMilestoneUpdate).Methods("PUT")
	mc.HandleFunc("/marcomm/missions/{id}/milestones/{mid}", controllers.MarcommMissionMilestoneDelete).Methods("DELETE")
	mc.HandleFunc("/marcomm/missions/{id}/members", controllers.MarcommMissionMembers).Methods("GET")
	mc.HandleFunc("/marcomm/missions/{id}/members/barang", controllers.MarcommMissionMemberBarang).Methods("GET")
	mc.HandleFunc("/marcomm/notifications", controllers.MarcommNotifications).Methods("GET")
	mc.HandleFunc("/marcomm/notifications", controllers.MarcommNotificationCreate).Methods("POST")
	mc.HandleFunc("/marcomm/notifications/{id}", controllers.MarcommNotificationGet).Methods("GET")
	mc.HandleFunc("/marcomm/notifications/{id}", controllers.MarcommNotificationUpdate).Methods("PUT", "POST")
	mc.HandleFunc("/marcomm/notifications/{id}/members", controllers.MarcommNotificationMembers).Methods("GET")
	mc.HandleFunc("/marcomm/notifications/{id}/member-pool", controllers.MarcommNotificationMemberPool).Methods("GET")
	mc.HandleFunc("/marcomm/notifications/{id}/members", controllers.MarcommNotificationAddMembers).Methods("POST")
	mc.HandleFunc("/marcomm/notifications/{id}/members/{memberId}", controllers.MarcommNotificationRemoveMember).Methods("DELETE")
	mc.HandleFunc("/marcomm/notifications/{id}/send", controllers.MarcommNotificationSend).Methods("POST")

	// Voucher
	mc.HandleFunc("/marcomm/voucher/generated", controllers.MarcommVoucherGenerated).Methods("GET")
	mc.HandleFunc("/marcomm/voucher/generated", controllers.MarcommVoucherGeneratedCreate).Methods("POST")
	mc.HandleFunc("/marcomm/voucher/generated/{id}", controllers.MarcommVoucherGeneratedGet).Methods("GET")
	mc.HandleFunc("/marcomm/voucher/generated/{id}/details", controllers.MarcommVoucherGeneratedDetails).Methods("GET")
	mc.HandleFunc("/marcomm/voucher/report", controllers.MarcommVoucherReport).Methods("GET")
	mc.HandleFunc("/marcomm/voucher/report/{id}/detail", controllers.MarcommVoucherReportDetail).Methods("GET")
	mc.HandleFunc("/marcomm/voucher/used", controllers.MarcommVoucherUsed).Methods("GET")

	// Master
	mc.HandleFunc("/marcomm/master/point-register", controllers.MarcommMasterPointRegister).Methods("GET")
	mc.HandleFunc("/marcomm/master/store-location", controllers.MarcommMasterStoreLocation).Methods("GET")
	mc.HandleFunc("/marcomm/master/store-location/{id}", controllers.MarcommMasterStoreLocationGet).Methods("GET")
	mc.HandleFunc("/marcomm/master/store-location/{id}", controllers.MarcommMasterStoreLocationUpdate).Methods("PUT")
	mc.HandleFunc("/marcomm/master/store-location/{id}/status", controllers.MarcommMasterStoreLocationStatus).Methods("PUT", "POST")
	mc.HandleFunc("/marcomm/master/contact-info", controllers.MarcommMasterContactInfo).Methods("GET")
	mc.HandleFunc("/marcomm/master/contact-info", controllers.MarcommMasterContactInfoUpdate).Methods("PUT", "POST")
	mc.HandleFunc("/marcomm/master/faq", controllers.MarcommMasterFaq).Methods("GET")
	mc.HandleFunc("/marcomm/master/voucher-category", controllers.MarcommMasterVoucherCategory).Methods("GET")
	mc.HandleFunc("/marcomm/master/gift-category", controllers.MarcommMasterGiftCategory).Methods("GET")
	mc.HandleFunc("/marcomm/master/faq-category", controllers.MarcommMasterFaqCategory).Methods("GET")
	mc.HandleFunc("/marcomm/master/special-holiday", controllers.MarcommMasterSpecialHoliday).Methods("GET")
	mc.HandleFunc("/marcomm/master/special-holiday", controllers.MarcommMasterSpecialHolidayCreate).Methods("POST")
	mc.HandleFunc("/marcomm/master/special-holiday/{id}", controllers.MarcommMasterSpecialHolidayGet).Methods("GET")
	mc.HandleFunc("/marcomm/master/special-holiday/{id}", controllers.MarcommMasterSpecialHolidayUpdate).Methods("PUT")
	mc.HandleFunc("/marcomm/master/special-holiday/{id}", controllers.MarcommMasterSpecialHolidayDelete).Methods("DELETE")
	mc.HandleFunc("/marcomm/master/special-holiday/{id}/status", controllers.MarcommMasterSpecialHolidayStatus).Methods("PUT", "POST")
	mc.HandleFunc("/marcomm/master/tier", controllers.MarcommMasterTier).Methods("GET")
	mc.HandleFunc("/marcomm/master/tier/{id}", controllers.MarcommMasterTierGet).Methods("GET")
	mc.HandleFunc("/marcomm/master/tier/{id}", controllers.MarcommMasterTierUpdate).Methods("PUT")
	mc.HandleFunc("/marcomm/master/tier/{id}/tags", controllers.MarcommMasterTierTags).Methods("GET")
	mc.HandleFunc("/marcomm/master/syarat-ketentuan", controllers.MarcommMasterSyaratKetentuan).Methods("GET")

	// Dashboard
	mc.HandleFunc("/marcomm/dashboard/summary", controllers.MarcommDashboardSummary).Methods("GET")

	// Analisa Member (dinamis per brand) — section: meta, overview, trend, retention, segment,
	// crossbrand, voucher, birthday, tier, profile, category, quality, segment-members
	mc.HandleFunc("/marcomm/analytics/member/{section}", controllers.MarcommMemberAnalytics).Methods("GET")

	// CUD
	mc.HandleFunc("/marcomm/promo/{id}/status", controllers.MarcommPromoStatus).Methods("PUT", "POST")
	mc.HandleFunc("/marcomm/app-vouchers/{id}/status", controllers.MarcommAppVoucherStatus).Methods("PUT", "POST")
	mc.HandleFunc("/marcomm/master/faq", controllers.MarcommMasterFaqCreate).Methods("POST")
	mc.HandleFunc("/marcomm/master/faq/{id}", controllers.MarcommMasterFaqUpdate).Methods("PUT")
	mc.HandleFunc("/marcomm/master/faq/{id}", controllers.MarcommMasterFaqDelete).Methods("DELETE")
	mc.HandleFunc("/marcomm/master/faq-category", controllers.MarcommMasterFaqCategoryCreate).Methods("POST")
	mc.HandleFunc("/marcomm/master/faq-category/{id}", controllers.MarcommMasterFaqCategoryUpdate).Methods("PUT")
	mc.HandleFunc("/marcomm/master/faq-category/{id}", controllers.MarcommMasterFaqCategoryDelete).Methods("DELETE")
	mc.HandleFunc("/marcomm/master/point-register", controllers.MarcommMasterPointRegisterCreate).Methods("POST")
	mc.HandleFunc("/marcomm/master/point-register/{id}", controllers.MarcommMasterPointRegisterUpdate).Methods("PUT")
	mc.HandleFunc("/marcomm/master/point-register/{id}", controllers.MarcommMasterPointRegisterDelete).Methods("DELETE")
	mc.HandleFunc("/marcomm/master/voucher-category", controllers.MarcommMasterVoucherCategoryCreate).Methods("POST")
	mc.HandleFunc("/marcomm/master/voucher-category/{id}", controllers.MarcommMasterVoucherCategoryUpdate).Methods("PUT")
	mc.HandleFunc("/marcomm/master/voucher-category/{id}", controllers.MarcommMasterVoucherCategoryDelete).Methods("DELETE")
	mc.HandleFunc("/marcomm/master/gift-category", controllers.MarcommMasterGiftCategoryCreate).Methods("POST")
	mc.HandleFunc("/marcomm/master/gift-category/{id}", controllers.MarcommMasterGiftCategoryUpdate).Methods("PUT")
	mc.HandleFunc("/marcomm/master/gift-category/{id}", controllers.MarcommMasterGiftCategoryDelete).Methods("DELETE")
	mc.HandleFunc("/marcomm/master/syarat-ketentuan", controllers.MarcommMasterSyaratKetentuanSave).Methods("PUT", "POST")
}

func RegisterStoreRoutes(router *mux.Router) {
	storeProtected := router.PathPrefix("/api/v1").Subrouter()
	storeProtected.Use(middleware.RbcaJWTMiddleware)
	storeProtected.Use(controllers.RbcaBodyParser)

	storeProtected.HandleFunc("/store/employee", controllers.GetStoreEmployeeList).Methods("GET")
	storeProtected.HandleFunc("/store/sales/asbc", controllers.GetStoreSalesByClassPrice).Methods("GET")
	storeProtected.HandleFunc("/store/sales/batch", controllers.GetStoreSalesBatch).Methods("GET")
	storeProtected.HandleFunc("/store/sales/manpower", controllers.GetStoreSalesManpower).Methods("GET")
	storeProtected.HandleFunc("/store/nik", controllers.GetStoreNikList).Methods("GET")
	storeProtected.HandleFunc("/store/sales/bestseller/instore", controllers.GetStoreSalesBestSellerInstore).Methods("GET")
	storeProtected.HandleFunc("/store/sales/bestseller/allstore", controllers.GetStoreSalesBestSellerAllStore).Methods("GET")
	storeProtected.HandleFunc("/store/item/promo", controllers.GetStoreItemPromo).Methods("GET")
	// SP (RBCA): xsp_api_promosi_bmsm_getrows (@p_store, @p_date, @bitparam)
	storeProtected.HandleFunc("/store/item/promo/bmsm", controllers.GetStorePromosiBmsm).Methods("GET")
	// SP (RBCA): xsp_api_promosi_bundling_getrows (@p_store, @p_date, @bitparam)
	storeProtected.HandleFunc("/store/item/promo/bundling", controllers.GetStorePromosiBundling).Methods("GET")
	storeProtected.HandleFunc("/store/sales/refund", controllers.GetStoreSalesRefund).Methods("GET")
	storeProtected.HandleFunc("/store/sales/refund/detail", controllers.GetStoreSalesRefundDetail).Methods("GET")

	// SP (RBCA): xsp_api_store_sales_dcr_getrow
	storeProtected.HandleFunc("/store/sales/dcr", controllers.GetStoreSalesDcrRbca).Methods("GET")
	// SP (RBCA): xsp_api_store_sales_dcr_detail_getrows (@p_from_date, @p_to_date, @p_store_id, @bitparam)
	storeProtected.HandleFunc("/store/sales/dcr-detail", controllers.GetStoreSalesDcrDetailRbca).Methods("GET")

	// SP (RBCA): xsp_api_dt_dcr_getrows (@p_from_date, @p_to_date, @p_store_id, @bitparam)
	storeProtected.HandleFunc("/store/setoran/slip-setoran-bank", controllers.GetStoreSlipSetoranBank).Methods("GET")
	// SP (RBCA): xsp_api_dt_dcr_image_insert — multipart images uploaded to Dropbox then saved
	storeProtected.HandleFunc("/store/setoran/slip-setoran-bank", controllers.CreateStoreSlipSetoranBank).Methods("POST")
	// SP (RBCA): xsp_api_dt_dcr_image_update — multipart images uploaded to Dropbox then saved
	storeProtected.HandleFunc("/store/setoran/slip-setoran-bank", controllers.UpdateStoreSlipSetoranBank).Methods("PUT")

	// Store Kas (RBCA)
	// SP: xsp_api_store_kas_getrows (@p_from_date, @p_to_date, @p_store_id, @bitparam)
	storeProtected.HandleFunc("/store/kas", controllers.GetStoreKas).Methods("GET")
	// SP: xsp_api_store_kas_delete (@p_id, @bitparam) — hanya status Baru
	storeProtected.HandleFunc("/store/kas", controllers.DeleteStoreKas).Methods("DELETE")
	// SP: xsp_api_store_kas_insert — multipart photo → Dropbox /uploads/kas/...
	storeProtected.HandleFunc("/store/kas", controllers.CreateStoreKas).Methods("POST")
	storeProtected.HandleFunc("/store/kas", controllers.UpdateStoreKas).Methods("PUT")
	storeProtected.HandleFunc("/store/kas", controllers.UpdateStoreKas).Methods("PATCH")
	// SP: xsp_api_store_kas_master_coa (@bitparam) — dropdown kategori COA
	storeProtected.HandleFunc("/store/kas/master-coa", controllers.GetStoreKasMasterCoa).Methods("GET")
	storeProtected.HandleFunc("/store/kas/realisasi/finance", controllers.GetStoreKasRealisasiFinance).Methods("GET")
	storeProtected.HandleFunc("/store/kas/realisasi/finance", controllers.UpdateStoreKasRealisasiFinance).Methods("PUT")
	storeProtected.HandleFunc("/store/kas/realisasi/manual", controllers.GetStoreKasRealisasiManual).Methods("GET")
	storeProtected.HandleFunc("/store/kas/realisasi/manual", controllers.UpdateStoreKasRealisasiManual).Methods("PUT")
	storeProtected.HandleFunc("/store/kas/pettycash", controllers.GetStoreKasPettyCash).Methods("GET")

	// EDC payment (Node bridge under ./edc — JWT required)
	storeProtected.HandleFunc("/payment/edc/start", controllers.EdcPaymentStart).Methods("POST")
	storeProtected.HandleFunc("/payment/edc/status", controllers.EdcPaymentStatus).Methods("POST")
	storeProtected.HandleFunc("/payment/edc/cancel", controllers.EdcPaymentCancel).Methods("POST")
}

func RegisterUserRoutes(router *mux.Router) {
	router.HandleFunc("/api/users/login", controllers.GetUsers).Methods("POST")
	//router.HandleFunc("/api/users", controllers.CreateUser).Methods("POST")
	//router.HandleFunc("/api/users/{id}", controllers.GetUser).Methods("GET")
}

func RegisterShopeeStockRoutes(router *mux.Router) {
	router.HandleFunc("/api/shopee/auth/callback", controllers.ShopeeAuthCallback).Methods("POST")
	// router.HandleFunc("/api/shopee/auth/token", controllers.ShopeeGetToken).Methods("POST")

}

func RegisterNewPosRoutes(router *mux.Router) {
	// SP: XSP_STOCK_BY_KATEGORI_GETROWS (@p_store_id, @p_kategori, @bitparam)
	router.HandleFunc("/api/newpos/stock/kategori", controllers.GetStockByKategori).Methods("GET")
	// SP: XSP_MASTER_KATEGORI_GETROWS (@p_store_id, @bitparam)
	router.HandleFunc("/api/newpos/master/kategori", controllers.GetMasterKategori).Methods("GET")
}

func RegisterEmployeeRoutes(router *mux.Router) {
	// Public tapi diamankan API Key (bukan JWT) — cek karyawan by NIK
	// SP: xsp_api_get_employee_by_nik (@p_nomor_induk, @bitparam)
	router.Handle("/api/v1/employee/by-nik",
		middleware.EmployeeAPIKeyMiddleware(http.HandlerFunc(controllers.GetEmployeeByNik)),
	).Methods("GET", "POST")

	// Diskon platinum — setelah login ESS, wajib JWT
	// SP: xsp_api_get_diskon_platinum (@p_nik, @p_year, @bitparam)
	router.Handle("/api/v1/employee/diskon-platinum",
		middleware.JWTMiddleware(http.HandlerFunc(controllers.GetEmployeeDiskonPlatinum)),
	).Methods("GET")
}
