/*
  Sales Konsinyasi (REG2) — list bill YORS / CRUSITA.
  Store boleh satu kode atau ALL. Tanggal memotong Tanggal_Transaksi.
  PLU master di-group supaya satu PLU tidak menggandakan baris.
*/
USE RBACESS;
GO
SET NOCOUNT ON;
GO

IF OBJECT_ID(N'dbo.xsp_ams_new_reg_rpt_sales_konsinyasi_getrows', N'P') IS NOT NULL
    DROP PROCEDURE dbo.xsp_ams_new_reg_rpt_sales_konsinyasi_getrows;
GO

CREATE PROCEDURE dbo.xsp_ams_new_reg_rpt_sales_konsinyasi_getrows
(
      @p_keywords varchar(200) = NULL
    , @p_from_date varchar(30) = NULL
    , @p_to_date varchar(30) = NULL
    , @p_is_active varchar(10) = NULL
    , @p_id_brand varchar(50) = NULL
    , @p_id_store varchar(50) = NULL
    , @p_brand varchar(50) = NULL
    , @p_store_id varchar(50) = NULL
    , @p_status varchar(50) = NULL
    , @p_kategori varchar(50) = NULL
    , @p_group varchar(50) = NULL
    , @p_dept varchar(50) = NULL
    , @p_department varchar(50) = NULL
    , @p_cabang varchar(50) = NULL
    , @p_id_cabang varchar(50) = NULL
    , @p_year varchar(10) = NULL
    , @p_month varchar(10) = NULL
    , @p_period varchar(20) = NULL
    , @p_tipe varchar(50) = NULL
    , @p_is_pajak varchar(10) = NULL
    , @p_id_mesin varchar(50) = NULL
    , @p_currentmonth varchar(10) = NULL
    , @p_tahun varchar(10) = NULL
    , @p_actor_nik varchar(50) = NULL
    , @p_plu varchar(80) = NULL
    , @p_article varchar(80) = NULL
    , @p_voucher varchar(80) = NULL
    , @p_invoice varchar(80) = NULL
    , @p_marketplace varchar(80) = NULL
    , @p_multi_store varchar(max) = NULL
    , @p_brand_filter varchar(80) = NULL
    , @p_brand_to varchar(50) = NULL
    , @p_store_to varchar(50) = NULL
    , @p_tgl varchar(30) = NULL
    , @p_provinsi varchar(80) = NULL
    , @p_kota varchar(80) = NULL
    , @p_id_member varchar(80) = NULL
    , @p_confirm_status varchar(50) = NULL
    , @p_gh_id varchar(50) = NULL
    , @p_id_gh varchar(50) = NULL
    , @bitparam varchar(max) OUTPUT
)
AS
BEGIN
    SET NOCOUNT ON;
    BEGIN TRY
        DECLARE @from date = TRY_CAST(NULLIF(LTRIM(RTRIM(ISNULL(@p_from_date, ''))), '') AS date);
        DECLARE @to date = TRY_CAST(NULLIF(LTRIM(RTRIM(ISNULL(@p_to_date, ''))), '') AS date);
        IF @from IS NULL SET @from = CAST(GETDATE() AS date);
        IF @to IS NULL SET @to = @from;
        IF @from > @to
        BEGIN
            DECLARE @swap date = @from;
            SET @from = @to;
            SET @to = @swap;
        END;

        DECLARE @brand varchar(20) = UPPER(LTRIM(RTRIM(ISNULL(COALESCE(NULLIF(@p_id_brand, ''), @p_brand), 'ALL'))));
        IF @brand IN ('', '0', 'ALL') SET @brand = 'ALL';
        IF @brand NOT IN ('ALL', 'YORS', 'CRUSITA')
        BEGIN
            SET @bitparam = (
                SELECT '4002500' AS responseCode,
                       'Brand harus ALL, YORS, atau CRUSITA' AS responseMessage
                FOR JSON PATH, WITHOUT_ARRAY_WRAPPER
            );
            RETURN;
        END;

        DECLARE @store varchar(30) = UPPER(LTRIM(RTRIM(ISNULL(COALESCE(NULLIF(@p_id_store, ''), @p_store_id), 'ALL'))));
        IF @store IN ('', '0', 'ALL') SET @store = 'ALL';

        DECLARE @tipe varchar(30) = UPPER(LTRIM(RTRIM(ISNULL(@p_tipe, ''))));

        IF OBJECT_ID(N'pos_server.dbo.TR_SALES_HEADER', N'U') IS NULL
           OR OBJECT_ID(N'pos_server.dbo.TR_SALES_DETAIL', N'U') IS NULL
           OR OBJECT_ID(N'pos_server.dbo.DT_PLU', N'U') IS NULL
        BEGIN
            SET @bitparam = (
                SELECT '4002500' AS responseCode,
                       'pos_server sales tables not reachable from RBACESS' AS responseMessage
                FOR JSON PATH, WITHOUT_ARRAY_WRAPPER
            );
            RETURN;
        END;

        IF @tipe = 'MANPOWER'
        BEGIN
            SET @bitparam = (
                SELECT '2002500' AS responseCode,
                       'success' AS responseMessage,
                       JSON_QUERY((
                           SELECT
                                 a.ID_Store AS ID_STORE,
                                 CONVERT(varchar(10), a.Tanggal_Transaksi, 120) AS TANGGAL,
                                 ISNULL(sp.ID_SALES, '') AS ID_SALES,
                                 ISNULL(du.User_Name, '') AS NAMA_SALES,
                                 c.BRAND,
                                 ISNULL(c.STYLE, '') AS STYLE,
                                 SUM(ISNULL(b.QTY, 1)) AS QTY,
                                 SUM(ISNULL(b.Net, 0)) AS NET
                           FROM pos_server.dbo.TR_SALES_HEADER AS a WITH (NOLOCK)
                           INNER JOIN pos_server.dbo.TR_SALES_DETAIL AS b WITH (NOLOCK)
                               ON b.ID_TR_SALES_HEADER = a.ID_TR_SALES_HEADER
                           INNER JOIN (
                               SELECT PLU,
                                      BRAND,
                                      MAX(STYLE) AS STYLE
                               FROM pos_server.dbo.DT_PLU WITH (NOLOCK)
                               WHERE BRAND IN ('YORS', 'CRUSITA')
                                 AND (@brand = 'ALL' OR BRAND = @brand)
                               GROUP BY PLU, BRAND
                           ) AS c ON c.PLU = b.PLU
                           OUTER APPLY (
                               SELECT TOP 1 LTRIM(RTRIM(p.ID_SALES)) AS ID_SALES
                               FROM pos_server.dbo.TR_SALES_PAYMENT AS p WITH (NOLOCK)
                               WHERE p.ID_TR_SALES_HEADER = a.ID_TR_SALES_HEADER
                                 AND NULLIF(LTRIM(RTRIM(ISNULL(p.ID_SALES, ''))), '') IS NOT NULL
                           ) AS sp
                           OUTER APPLY (
                               SELECT TOP 1 LTRIM(RTRIM(u.User_Name)) AS User_Name
                               FROM pos_server.dbo.dt_user AS u WITH (NOLOCK)
                               WHERE u.User_NIK = sp.ID_SALES
                               ORDER BY CASE WHEN NULLIF(LTRIM(RTRIM(u.User_Name)), '-') IS NULL THEN 1 ELSE 0 END, u.User_Name
                           ) AS du
                           WHERE a.Tanggal_Transaksi >= @from
                             AND a.Tanggal_Transaksi < DATEADD(DAY, 1, @to)
                             AND a.ID_Store <> '7777'
                             AND (@store = 'ALL' OR a.ID_Store = @store)
                           GROUP BY a.ID_Store,
                                    CONVERT(varchar(10), a.Tanggal_Transaksi, 120),
                                    ISNULL(sp.ID_SALES, ''),
                                    ISNULL(du.User_Name, ''),
                                    c.BRAND,
                                    ISNULL(c.STYLE, '')
                           ORDER BY TANGGAL DESC, a.ID_Store, c.BRAND, ISNULL(du.User_Name, '')
                           FOR JSON PATH
                       )) AS data
                FOR JSON PATH, WITHOUT_ARRAY_WRAPPER
            );
            RETURN;
        END;

        SET @bitparam = (
            SELECT '2002500' AS responseCode,
                   'success' AS responseMessage,
                   JSON_QUERY((
                       SELECT
                             LEFT(a.ID_TR_SALES_HEADER, 6) + RIGHT(a.ID_TR_SALES_HEADER, 6) AS BillCode,
                             CONVERT(varchar(19), a.Tanggal_Transaksi, 120) AS Tanggal_Transaksi,
                             a.ID_Store AS ID_STORE,
                             c.BRAND,
                             c.PLU,
                             c.ARTICLE,
                             c.DESKRIPSI,
                             c.STYLE,
                             b.Net
                       FROM pos_server.dbo.TR_SALES_HEADER AS a WITH (NOLOCK)
                       INNER JOIN pos_server.dbo.TR_SALES_DETAIL AS b WITH (NOLOCK)
                           ON b.ID_TR_SALES_HEADER = a.ID_TR_SALES_HEADER
                       INNER JOIN (
                           SELECT PLU,
                                  BRAND,
                                  MAX(ARTICLE) AS ARTICLE,
                                  MAX(DESKRIPSI) AS DESKRIPSI,
                                  MAX(STYLE) AS STYLE
                           FROM pos_server.dbo.DT_PLU WITH (NOLOCK)
                           WHERE BRAND IN ('YORS', 'CRUSITA')
                             AND (@brand = 'ALL' OR BRAND = @brand)
                           GROUP BY PLU, BRAND
                       ) AS c ON c.PLU = b.PLU
                       WHERE a.Tanggal_Transaksi >= @from
                         AND a.Tanggal_Transaksi < DATEADD(DAY, 1, @to)
                         AND a.ID_Store <> '7777'
                         AND (@store = 'ALL' OR a.ID_Store = @store)
                       ORDER BY a.Tanggal_Transaksi DESC, a.ID_Store, LEFT(a.ID_TR_SALES_HEADER, 6) + RIGHT(a.ID_TR_SALES_HEADER, 6)
                       FOR JSON PATH
                   )) AS data
            FOR JSON PATH, WITHOUT_ARRAY_WRAPPER
        );
    END TRY
    BEGIN CATCH
        SET @bitparam = (
            SELECT '4002500' AS responseCode, ERROR_MESSAGE() AS responseMessage
            FOR JSON PATH, WITHOUT_ARRAY_WRAPPER
        );
    END CATCH
END
GO

DECLARE @mods TABLE (
    module_code varchar(40) NOT NULL PRIMARY KEY,
    module_name varchar(100) NOT NULL,
    parent_module_code varchar(40) NULL,
    endpoint_path varchar(200) NOT NULL,
    sort_no int NOT NULL
);

INSERT INTO @mods (module_code, module_name, parent_module_code, endpoint_path, sort_no) VALUES
    ('REG_RPT_SALES_KONSINYASI', 'Sales Konsinyasi', 'REG_GRP_SALES', '/admin/regional/rpt/sales/sales-konsinyasi', 76);

INSERT INTO dbo.RBAC_Module (module_code, module_name, parent_module_code, endpoint_path, sort_no, is_active, created_by)
SELECT m.module_code, m.module_name, m.parent_module_code, m.endpoint_path, m.sort_no, 1, 'REG_SALES_KONSINYASI'
FROM @mods AS m
WHERE NOT EXISTS (SELECT 1 FROM dbo.RBAC_Module AS x WHERE x.module_code = m.module_code);

UPDATE m
SET m.module_name = t.module_name,
    m.parent_module_code = t.parent_module_code,
    m.endpoint_path = t.endpoint_path,
    m.sort_no = t.sort_no,
    m.is_active = 1,
    m.updated_by = 'REG_SALES_KONSINYASI',
    m.updated_at = SYSUTCDATETIME()
FROM dbo.RBAC_Module AS m
INNER JOIN @mods AS t ON t.module_code = m.module_code;

DECLARE @role_id int = (SELECT role_id FROM dbo.RBAC_Role WHERE role_code = 'REGIONAL');
INSERT INTO dbo.RBAC_RolePermission (role_id, module_id, permission_id, is_active, created_by)
SELECT @role_id, m.module_id, p.permission_id, 1, 'REG_SALES_KONSINYASI'
FROM dbo.RBAC_Module AS m
CROSS JOIN dbo.RBAC_Permission AS p
WHERE m.module_code = 'REG_RPT_SALES_KONSINYASI'
  AND p.permission_code IN ('VIEW','CREATE','UPDATE','DELETE','EXPORT')
  AND @role_id IS NOT NULL
  AND NOT EXISTS (
    SELECT 1 FROM dbo.RBAC_RolePermission rp
    WHERE rp.role_id = @role_id AND rp.module_id = m.module_id AND rp.permission_id = p.permission_id
  );
GO
