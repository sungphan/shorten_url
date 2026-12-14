# TinyR URL Shortener – Backend

TinyR là hệ thống rút gọn URL được phát triển bằng Golang, hướng đến hiệu năng cao, bảo mật và khả năng mở rộng.  
Dự án áp dụng Service-Oriented Architecture kết hợp kiến trúc nhiều lớp (Clean Architecture) để dễ bảo trì và mở rộng.

## Công nghệ chính

| Lĩnh vực        | Công nghệ        |
|----------------|------------------|
| Ngôn ngữ        | Go (Golang)      |
| Web Framework   | Gin              |
| Database        | PostgreSQL (Cloud SQL hoặc PostgreSQL khác) |
| ORM             | GORM             |
| Rate limiting   | Redis            |
| Auth            | JWT + Firebase Authentication (Google, email/mật khẩu) |
| Email xác thực | Firebase Authentication |
| **[Frontend UI](https://github.com/sung2708/shorten_url_ui/tree/main/src)**| React, Vite, Tailwind CSS |

## Kiến trúc thư mục
```
├── internal/
│ ├── config/ # Đọc .env
│ ├── handler/ # HTTP Controller
│ ├── middleware/ # Auth, Verification
│ ├── model/ # GORM Models
│ ├── repository/ # PostgreSQL + Redis
│ └── service/ # Business Logic
├── router/ # Routes & Middleware
└── main.go # App entrypoint
```
## Tính năng nổi bật

- Redis giới hạn số request theo IP; redirect đọc trực tiếp từ PostgreSQL.
- Xác thực hai lớp: JWT + trạng thái tài khoản `is_verified`.
- Firebase gửi liên kết xác minh email và đặt lại mật khẩu.
- Middleware phân tầng truy cập: chỉ đăng nhập / chỉ verified / public.
- Sử dụng biến môi trường (.env) để bảo mật thông tin hệ thống.
## Sửa và xóa link

Dùng `id` dạng chuỗi từ kết quả `GET /api/v1/links` khi gọi `GET /api/v1/links/:code/stats?id=42&days=30`, `PATCH` hoặc `DELETE /api/v1/links/:code?id=42`. Thiếu ID hoặc ID không hợp lệ trả về 400. Nếu alias đã trỏ đến link khác của cùng tài khoản, API trả về 404. Tải lại danh sách trước khi thao tác tiếp. Triển khai UI và API cùng phiên bản.

## Hướng dẫn chạy

### 1. Clone và cài dependencies
```bash
git clone https://github.com/sung2708/shorten_url
shorten_url
go mod tidy
```
### 2. Tạo file `.env`

Copy từ file mẫu rồi điền giá trị: `cp .env.example .env`. Mọi URL (domain link rút gọn, origin của UI, …) đều đọc từ `.env`, không viết cứng trong code.
```
PORT="
JWT_SECRET="<random-secret>"
REDIS_HOST=""
REDIS_USER="
REDIS_PASSWORD="
# Cloud SQL socket DSN; URL-encode username/password as needed.
DATABASE_URL="postgresql://USER:PASSWORD@/DB?host=/cloudsql/PROJECT:REGION:INSTANCE"
DIRECT_URL=""
DB_MAX_OPEN_CONNS="10"
FIREBASE_PROJECT_ID=""
FIREBASE_API_KEY=""
FIREBASE_AUTH_DOMAIN=""
# URL
PUBLIC_BASE_URL="https://your-domain"   # domain chung cho UI, API và link rút gọn
STATIC_DIR=""                           # thư mục build của UI; để trống = chỉ chạy API
CORS_ALLOWED_ORIGINS=""                 # chỉ cần khi UI chạy ở domain khác
BLOCKED_HOSTS=""                        # domain khác không cho rút gọn
# Tuỳ chọn
TRUSTED_PROXIES=""        # IP/CIDR của reverse proxy, để rate limit lấy đúng IP client
```
### 3. Database (PostgreSQL)

Đặt `DATABASE_URL` trỏ đến PostgreSQL. Schema được quản lý bằng các file SQL có phiên bản trong `internal/database/migrations/`; app chạy migration khi khởi động hoặc dùng lệnh `go run ./cmd/api migrate`. Migration đầu yêu cầu database chưa có bảng ứng dụng; database cũ cần sao lưu và chuyển dữ liệu sau khi đối chiếu. Với kết nối từ xa, cấu hình TLS xác thực phù hợp.

### 4. Chạy ứng dụng

```bash
go run ./cmd/api/main.go
# or
air
```
Ứng dụng mặc định chạy tại: `http://localhost:8080`

### 5. UI, API và link rút gọn trên cùng một domain
Backend phục vụ luôn bản build của [UI](https://github.com/sung2708/shorten_url_ui) khi có `STATIC_DIR`:

| Đường dẫn | Xử lý |
|-----------|-------|
| `/api/v1/...` | API |
| `/<code>` | Redirect 302 tới URL gốc (nếu là link rút gọn) |
| Còn lại (`/`, `/auth`, `/assets/...`) | File tĩnh của UI, hoặc `index.html` để React Router hiển thị trang |

**Phát triển:** chạy `air` ở đây và `pnpm dev` trong `shorten_url_ui/src` (Vite proxy `/api/v1` sang `:8080`).

**Chạy thử như production trên máy:**
```bash
(cd ../shorten_url_ui/src && pnpm build)
STATIC_DIR=../shorten_url_ui/src/dist air
```
Mở `http://localhost:8080`.

**Docker (một image chứa cả UI và API):**
```bash
docker build --build-context ui=../shorten_url_ui/src -t tinyr .
docker run --env-file .env -p 8080:8080 tinyr
```
Chỉ API: `docker build --target api -t tinyr-api .`

Project by **sung2708**

## Deploy

- **Render:** `develop` dùng `render.staging.yaml` và image `tinyr-staging`; `main` dùng `render.yaml` và image `tinyr`. Hai workflow chỉ build FE từ nhánh tương ứng (hoặc commit thuộc nhánh đó), và dùng deploy hook riêng. FE preview hiện tại là static site riêng trên `develop`; staging đầy đủ dùng URL của service `tinyr-staging`.
- **Google Cloud:** Cloud Run (`deploy/cloudrun.sh`) hoặc VM với Docker Compose và Caddy (`deploy/vm/`).

Firebase gửi email xác minh và đặt lại mật khẩu. Bật Email/Password và Google trong Firebase Authentication; cấp quyền `roles/firebaseauth.viewer` cho service account để kiểm tra thu hồi phiên.

Đăng nhập dùng Firebase Authentication; cấu hình `FIREBASE_PROJECT_ID`, `FIREBASE_API_KEY`, `FIREBASE_AUTH_DOMAIN`. Trên Render, cung cấp thêm `FIREBASE_SERVICE_ACCOUNT_JSON` và thêm domain ứng dụng vào Firebase Authorized domains.

`PUBLIC_BASE_URL` là origin công khai dùng cho link rút gọn, canonical và ảnh chia sẻ trang chủ. Production dùng `PUBLIC_BASE_URL=https://rutgon.site`. Với service có sẵn, kiểm tra biến này trên Render khi áp dụng Blueprint. Sau deploy, CI kiểm tra các trang tiếng Việt và tiếng Anh cùng robots.txt, sitemap.xml, metadata và ID image đang chạy. Staging đặt `SEO_NOINDEX=true` để yêu cầu công cụ tìm kiếm không lập chỉ mục.

Render tự cung cấp `RENDER_EXTERNAL_HOSTNAME`, ứng dụng chặn domain này để tránh tự chuyển hướng lặp. Thêm các domain phụ khác của ứng dụng vào `BLOCKED_HOSTS`.

Để triển khai trên Render:

1. Tạo GitHub Actions secret `UI_REPO_TOKEN` trong repo API, có quyền đọc repo UI. Đẩy `develop` của cả hai repo, chờ CI kiểm tra và build image staging. Render FE preview có auto-deploy riêng nên có thể cập nhật trước khi CI hoàn tất.
2. Thêm registry credential `ghcr` trên Render. Tạo Blueprint staging từ nhánh `develop`, đường dẫn `render.staging.yaml`; điền `DATABASE_URL`, `PUBLIC_BASE_URL`, `BLOCKED_HOSTS` và cấu hình Firebase của **staging**. Đặt `CORS_ALLOWED_ORIGINS` thành origin của FE preview (gồm https, không kèm đường dẫn). Trên preview, đặt `VITE_API_BASE_URL` thành URL staging kèm `/api/v1` rồi build lại. Dùng PostgreSQL và Firebase project riêng với production. `JWT_SECRET` được Blueprint tạo; `REDIS_URL` được lấy từ Key Value staging.
3. Thêm deploy hook staging vào GitHub Actions secret `RENDER_STAGING_DEPLOY_HOOK_URL`. Với repo UI, secret `API_REPO_DISPATCH_TOKEN` cần quyền Actions read/write trên repo API để kích hoạt build API khi UI thay đổi. GitHub chỉ cho dispatch workflow khi file workflow đã tồn tại trên nhánh mặc định của repo API; trước khi merge workflow vào `main`, cập nhật staging bằng cách chạy lại workflow API trên `develop` sau khi push API.
4. Sau khi kiểm thử, merge FE `develop` vào `main`, rồi API `develop` vào `main`. Tạo Blueprint production từ `main` và `render.yaml`, dùng database, Firebase và secret riêng; thêm hook production vào secret `RENDER_DEPLOY_HOOK_URL`. Không đặt hook production trong secret staging hoặc ngược lại. Nếu hook của nhánh chưa có, CI chỉ build image và bỏ qua deploy.

Render chỉ cho một Key Value free hoạt động trong mỗi workspace. Nếu staging và production cùng chạy, cần dùng gói trả phí hoặc Redis tương thích riêng cho một môi trường; không dùng chung key, database hay credentials. Bản free chỉ lưu rate-limit trong RAM và reset khi restart. Migration đầu chỉ chạy trên database chưa có bảng app cũ; sao lưu và thử restore trước khi chuyển dữ liệu.
