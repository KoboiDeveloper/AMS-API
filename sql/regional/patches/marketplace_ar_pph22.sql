/* PPH22 is a deduction, same role as KOMISI_DINAMIS. */
IF COL_LENGTH(N'dbo.MARKETPLACE_AR', N'PPH22') IS NULL
BEGIN
    ALTER TABLE dbo.MARKETPLACE_AR
        ADD PPH22 decimal(18, 0) NOT NULL CONSTRAINT DF_MARKETPLACE_AR_PPH22 DEFAULT (0);
END
GO

DECLARE @sql nvarchar(max);
DECLARE @old nvarchar(max);
DECLARE @new nvarchar(max);
DECLARE @hits int;

/* xsp_get_ar_marketplace_getrow */
SELECT @sql = OBJECT_DEFINITION(OBJECT_ID(N'dbo.xsp_get_ar_marketplace_getrow'));
IF @sql IS NULL
BEGIN
    RAISERROR('xsp_get_ar_marketplace_getrow tidak ketemu.', 16, 1);
    RETURN;
END
IF CHARINDEX(N',PPH22', @sql) = 0
BEGIN
    SET @old = N',KOMISI_DINAMIS' + CHAR(13) + CHAR(10) + CHAR(13) + CHAR(10) + N'  FROM';
    SET @new = N',KOMISI_DINAMIS' + CHAR(13) + CHAR(10) + CHAR(9) + N'  ,PPH22' + CHAR(13) + CHAR(10) + CHAR(13) + CHAR(10) + N'  FROM';
    SET @hits = (LEN(@sql) - LEN(REPLACE(@sql, @old, N''))) / NULLIF(LEN(@old), 0);
    IF @hits <> 1
    BEGIN
        RAISERROR('getrow: pola KOMISI_DINAMIS ketemu %d kali.', 16, 1, @hits);
        RETURN;
    END
    SET @sql = REPLACE(REPLACE(REPLACE(@sql, N'CREATE procedure', N'ALTER procedure'), N'CREATE PROCEDURE', N'ALTER PROCEDURE'), @old, @new);
    EXEC sys.sp_executesql @sql;
END
GO

DECLARE @sql nvarchar(max);
DECLARE @old nvarchar(max);
DECLARE @new nvarchar(max);
DECLARE @hits int;

/* xsp_ar_marketplace_lookup_update */
SELECT @sql = OBJECT_DEFINITION(OBJECT_ID(N'dbo.xsp_ar_marketplace_lookup_update'));
IF @sql IS NULL
BEGIN
    RAISERROR('xsp_ar_marketplace_lookup_update tidak ketemu.', 16, 1);
    RETURN;
END
IF CHARINDEX(N'@p_pph22', @sql) = 0
BEGIN
    SET @old = N'@p_komisi_dinamis' + CHAR(9) + N'decimal(18,0)' + CHAR(13) + CHAR(10) + N'--,@p_document';
    SET @new = N'@p_komisi_dinamis' + CHAR(9) + N'decimal(18,0)' + CHAR(13) + CHAR(10)
        + N',@p_pph22' + CHAR(9) + CHAR(9) + N'decimal(18,0)' + CHAR(13) + CHAR(10) + N'--,@p_document';
    SET @hits = (LEN(@sql) - LEN(REPLACE(@sql, @old, N''))) / NULLIF(LEN(@old), 0);
    IF @hits <> 1
    BEGIN
        RAISERROR('lookup_update param: pola ketemu %d kali.', 16, 1, @hits);
        RETURN;
    END
    SET @sql = REPLACE(@sql, @old, @new);

    SET @old = N'-isnull(@p_komisi_dinamis,0)';
    SET @new = N'-isnull(@p_komisi_dinamis,0) - isnull(@p_pph22,0)';
    SET @hits = (LEN(@sql) - LEN(REPLACE(@sql, @old, N''))) / NULLIF(LEN(@old), 0);
    IF @hits <> 1
    BEGIN
        RAISERROR('lookup_update total: pola ketemu %d kali.', 16, 1, @hits);
        RETURN;
    END
    SET @sql = REPLACE(@sql, @old, @new);

    SET @old = N'KOMISI_DINAMIS' + REPLICATE(N' ', 8) + N'= @p_komisi_dinamis';
    SET @new = @old + CHAR(13) + CHAR(10) + CHAR(9) + N'  ,PPH22' + REPLICATE(N' ', 15) + N'= @p_pph22';
    SET @hits = (LEN(@sql) - LEN(REPLACE(@sql, @old, N''))) / NULLIF(LEN(@old), 0);
    IF @hits <> 1
    BEGIN
        RAISERROR('lookup_update set: pola ketemu %d kali.', 16, 1, @hits);
        RETURN;
    END
    SET @sql = REPLACE(REPLACE(REPLACE(@sql, N'CREATE procedure', N'ALTER procedure'), N'CREATE PROCEDURE', N'ALTER PROCEDURE'), @old, @new);
    EXEC sys.sp_executesql @sql;
END
GO

DECLARE @sql nvarchar(max);
DECLARE @old nvarchar(max);
DECLARE @new nvarchar(max);
DECLARE @hits int;

/* xsp_ar_marketplace_lookup_insert — simpan kolom. Procedure ini tidak menghitung TOTALAR. */
SELECT @sql = OBJECT_DEFINITION(OBJECT_ID(N'dbo.xsp_ar_marketplace_lookup_insert'));
IF @sql IS NULL
BEGIN
    RAISERROR('xsp_ar_marketplace_lookup_insert tidak ketemu.', 16, 1);
    RETURN;
END
IF CHARINDEX(N'@p_pph22', @sql) = 0
BEGIN
    SET @old = N'@p_komisi_dinamis' + CHAR(9) + N'decimal(18,0)' + CHAR(13) + CHAR(10) + CHAR(13) + CHAR(10) + N')';
    SET @new = N'@p_komisi_dinamis' + CHAR(9) + N'decimal(18,0)' + CHAR(13) + CHAR(10)
        + N',@p_pph22' + CHAR(9) + CHAR(9) + N'decimal(18,0)' + CHAR(13) + CHAR(10) + CHAR(13) + CHAR(10) + N')';
    SET @hits = (LEN(@sql) - LEN(REPLACE(@sql, @old, N''))) / NULLIF(LEN(@old), 0);
    IF @hits <> 1
    BEGIN
        RAISERROR('lookup_insert param: pola ketemu %d kali.', 16, 1, @hits);
        RETURN;
    END
    SET @sql = REPLACE(@sql, @old, @new);

    SET @old = N',KOMISI_DINAMIS ' + CHAR(13) + CHAR(10) + N')';
    SET @new = N',KOMISI_DINAMIS ' + CHAR(13) + CHAR(10) + CHAR(9) + N'  ,PPH22 ' + CHAR(13) + CHAR(10) + N')';
    SET @hits = (LEN(@sql) - LEN(REPLACE(@sql, @old, N''))) / NULLIF(LEN(@old), 0);
    IF @hits <> 1
    BEGIN
        RAISERROR('lookup_insert column: pola ketemu %d kali.', 16, 1, @hits);
        RETURN;
    END
    SET @sql = REPLACE(@sql, @old, @new);

    SET @old = N',@p_komisi_dinamis ' + CHAR(13) + CHAR(10) + CHAR(9) + N'  )';
    SET @new = N',@p_komisi_dinamis ' + CHAR(13) + CHAR(10) + CHAR(9) + N'  ,@p_pph22 ' + CHAR(13) + CHAR(10) + CHAR(9) + N'  )';
    SET @hits = (LEN(@sql) - LEN(REPLACE(@sql, @old, N''))) / NULLIF(LEN(@old), 0);
    IF @hits <> 1
    BEGIN
        RAISERROR('lookup_insert value: pola ketemu %d kali.', 16, 1, @hits);
        RETURN;
    END
    SET @sql = REPLACE(REPLACE(REPLACE(@sql, N'CREATE procedure', N'ALTER procedure'), N'CREATE PROCEDURE', N'ALTER PROCEDURE'), @old, @new);
    EXEC sys.sp_executesql @sql;
END
GO
