/* TikTok Shop Keuangan > Transaksi (statement + detail settlement). */
IF OBJECT_ID(N'dbo.tiktok_finance_statement', N'U') IS NULL
BEGIN
  CREATE TABLE dbo.tiktok_finance_statement (
    shop_id varchar(64) NOT NULL,
    statement_id varchar(64) NOT NULL,
    statement_time datetime2 NULL,
    statement_time_unix bigint NULL,
    payment_status nvarchar(40) NULL,
    currency varchar(8) NULL,
    payable_amount decimal(18, 4) NULL,
    settlement_amount decimal(18, 4) NULL,
    revenue_amount decimal(18, 4) NULL,
    fee_tax_amount decimal(18, 4) NULL,
    shipping_cost_amount decimal(18, 4) NULL,
    adjustment_amount decimal(18, 4) NULL,
    reserve_amount decimal(18, 4) NULL,
    transaction_count int NULL,
    synced_at datetime2 NOT NULL CONSTRAINT DF_tiktok_fin_stmt_sync DEFAULT (SYSUTCDATETIME()),
    CONSTRAINT PK_tiktok_finance_statement PRIMARY KEY (shop_id, statement_id)
  );
END
GO

IF OBJECT_ID(N'dbo.tiktok_finance_transaction', N'U') IS NULL
BEGIN
  CREATE TABLE dbo.tiktok_finance_transaction (
    shop_id varchar(64) NOT NULL,
    statement_id varchar(64) NOT NULL,
    transaction_id varchar(64) NOT NULL,
    order_id varchar(64) NULL,
    adjustment_id varchar(64) NULL,
    related_order_id varchar(64) NULL,
    transaction_type nvarchar(80) NULL,
    currency varchar(8) NULL,
    order_create_time datetime2 NULL,
    order_create_unix bigint NULL,
    settlement_time datetime2 NULL,
    settlement_unix bigint NULL,
    settlement_amount decimal(18, 4) NULL,
    revenue_amount decimal(18, 4) NULL,
    fee_tax_amount decimal(18, 4) NULL,
    shipping_cost_amount decimal(18, 4) NULL,
    adjustment_amount decimal(18, 4) NULL,
    product_detail nvarchar(1000) NULL,
    order_source nvarchar(200) NULL,
    flat_json nvarchar(max) NULL,
    raw_json nvarchar(max) NULL,
    synced_at datetime2 NOT NULL CONSTRAINT DF_tiktok_fin_txn_sync DEFAULT (SYSUTCDATETIME()),
    CONSTRAINT PK_tiktok_finance_transaction PRIMARY KEY (shop_id, statement_id, transaction_id)
  );
  CREATE INDEX IX_tiktok_fin_txn_shop_settle ON dbo.tiktok_finance_transaction (shop_id, settlement_unix);
  CREATE INDEX IX_tiktok_fin_txn_shop_order ON dbo.tiktok_finance_transaction (shop_id, order_id);
  CREATE INDEX IX_tiktok_fin_txn_type ON dbo.tiktok_finance_transaction (shop_id, transaction_type);
END
GO
