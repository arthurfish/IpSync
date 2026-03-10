# IP 同步工具 - 用于校园网远程桌面访问

## 用法

```
ipsync          - 后台运行，每 10 分钟上传本机 IP 到 Supabase
ipsync get      - 从 Supabase 获取 IP 并复制到剪贴板
ipsync install  - 安装为 Windows 计划任务（开机自启）
```

## 快速开始

### 1. 创建 Supabase 数据库

访问 [supabase.com](https://supabase.com) 创建免费项目，然后执行 SQL：

```sql
CREATE TABLE ip_addresses (
  id BIGINT PRIMARY KEY GENERATED ALWAYS AS IDENTITY,
  ip_address TEXT NOT NULL,
  updated_at TIMESTAMPTZ DEFAULT NOW()
);

ALTER TABLE ip_addresses ENABLE ROW LEVEL SECURITY;

CREATE POLICY "允许匿名访问" ON ip_addresses FOR ALL USING (true);
```

### 2. 配置

复制并编辑配置文件：

```bash
cp config.example.json config.json
```

填入你的 Supabase 信息：

```json
{
  "supabase_url": "https://你的项目 ID.supabase.co",
  "supabase_key": "你的 anon 密钥",
  "table_name": "ip_addresses",
  "interval_minutes": 10,
  "clipboard_delay_seconds": 5
}
```

### 3. 编译

```bash
go build -o ipsync.exe
```

### 4. 安装（可选）

```bash
# 安装为开机自启
.\ipsync.exe install

# 或直接运行
.\ipsync.exe
```

### 5. 获取 IP

```bash
.\ipsync.exe get
```

IP 会自动复制到剪贴板。
