/* Menu Laporan: Voucher New Member, langsung di bawah Birthday Voucher.
   Hak akses disalin dari siapa pun yang sudah boleh membuka Birthday Voucher. */
IF NOT EXISTS (SELECT 1 FROM dbo.RBAC_Module WHERE module_code = 'MAR_RPT_NEWMBR')
    INSERT INTO dbo.RBAC_Module (module_code, module_name, parent_module_code, endpoint_path, sort_no, is_active, created_by)
    VALUES ('MAR_RPT_NEWMBR', 'Voucher New Member', 'MAR_REPORT', '/admin/marcomm/report/voucher-new-member', 40, 1, 'MARCOMM_SEED');

UPDATE dbo.RBAC_Module
   SET module_name = 'Voucher New Member',
       parent_module_code = 'MAR_REPORT',
       endpoint_path = '/admin/marcomm/report/voucher-new-member',
       sort_no = 40,
       is_active = 1,
       updated_by = 'MARCOMM_SEED',
       updated_at = SYSUTCDATETIME()
 WHERE module_code = 'MAR_RPT_NEWMBR';

INSERT INTO dbo.RBAC_RolePermission (role_id, module_id, permission_id, is_active, created_by)
SELECT src.role_id, neu.module_id, src.permission_id, 1, 'MARCOMM_SEED'
FROM dbo.RBAC_RolePermission AS src
INNER JOIN dbo.RBAC_Module AS bday ON bday.module_id = src.module_id AND bday.module_code = 'MAR_RPT_BDAY'
INNER JOIN dbo.RBAC_Module AS neu ON neu.module_code = 'MAR_RPT_NEWMBR'
WHERE src.is_active = 1
  AND NOT EXISTS (
        SELECT 1
        FROM dbo.RBAC_RolePermission AS rp
        WHERE rp.role_id = src.role_id
          AND rp.module_id = neu.module_id
          AND rp.permission_id = src.permission_id
    );
