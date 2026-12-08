/* TikTok Shop multi-shop auth (Celcius / Celcius Woman / Mississippi / Queensland). */
IF OBJECT_ID(N'dbo.tiktok_shop_auth', N'U') IS NULL
BEGIN
  CREATE TABLE dbo.tiktok_shop_auth (
    shop_id varchar(64) NOT NULL CONSTRAINT PK_tiktok_shop_auth PRIMARY KEY,
    shop_name nvarchar(200) NULL,
    shop_cipher nvarchar(256) NULL,
    brand_label nvarchar(100) NULL,
    access_token nvarchar(max) NULL,
    refresh_token nvarchar(max) NULL,
    access_expire_at datetime2 NULL,
    refresh_expire_at datetime2 NULL,
    open_id nvarchar(128) NULL,
    seller_name nvarchar(200) NULL,
    updated_at datetime2 NOT NULL CONSTRAINT DF_tiktok_shop_auth_upd DEFAULT (SYSUTCDATETIME()),
    created_at datetime2 NOT NULL CONSTRAINT DF_tiktok_shop_auth_cre DEFAULT (SYSUTCDATETIME())
  );
END
