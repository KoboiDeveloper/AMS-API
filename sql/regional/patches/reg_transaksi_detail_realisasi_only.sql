/* Transaksi detail hanya invoice yang sudah ada tanggal realisasi.
   Periode mengikuti TGL_REALISASI, bukan TGL_KONFIRMASI. */
DECLARE @sql nvarchar(max);
SELECT @sql = OBJECT_DEFINITION(OBJECT_ID(N'dbo.xsp_get_detail_brackdown_ar'));
IF @sql IS NULL
BEGIN
    RAISERROR('xsp_get_detail_brackdown_ar tidak ketemu.', 16, 1);
    RETURN;
END;

SET @sql = REPLACE(@sql, N'CREATE procedure', N'ALTER procedure');
SET @sql = REPLACE(@sql, N'CREATE PROCEDURE', N'ALTER PROCEDURE');
SET @sql = REPLACE(
    @sql,
    N'datediff(day,A.TGL_KONFIRMASI,@p_from_date)<= 0 and  datediff(day,A.TGL_KONFIRMASI,@p_to_date)>= 0',
    N'b.TGL_REALISASI IS NOT NULL and datediff(day,b.TGL_REALISASI,@p_from_date)<= 0 and datediff(day,b.TGL_REALISASI,@p_to_date)>= 0'
);

EXEC sys.sp_executesql @sql;
