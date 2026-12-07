/*
  Portal RBACESS
  - email nullable on RBAC_AuthUser (SCM join key to DT_GROUP_USER; empty for non-SCM accounts)
  - SCM shell module at /admin/scm
  - VIEW for roles that already administer the portal (ADMIN* modules) and SUPERADMIN
*/
IF COL_LENGTH('dbo.RBAC_AuthUser', 'email') IS NULL
BEGIN
    ALTER TABLE dbo.RBAC_AuthUser ADD email varchar(255) NULL;
END;

IF NOT EXISTS (SELECT 1 FROM dbo.RBAC_Module WHERE module_code = 'SCM')
BEGIN
    INSERT INTO dbo.RBAC_Module (module_code, module_name, parent_module_code, endpoint_path, sort_no, is_active, created_by)
    VALUES ('SCM', 'SCM', NULL, '/admin/scm', 500, 1, 'SCM_SHELL');
END;

INSERT INTO dbo.RBAC_RolePermission (role_id, module_id, permission_id, is_active, created_by)
SELECT r.role_id, m.module_id, p.permission_id, 1, 'SCM_SHELL'
FROM dbo.RBAC_Role AS r
CROSS JOIN dbo.RBAC_Module AS m
CROSS JOIN dbo.RBAC_Permission AS p
WHERE m.module_code = 'SCM'
  AND p.permission_code = 'VIEW'
  AND (
        r.role_code = 'SUPERADMIN'
        OR r.role_id IN (
            SELECT rp.role_id
            FROM dbo.RBAC_RolePermission AS rp
            INNER JOIN dbo.RBAC_Module AS am ON am.module_id = rp.module_id
            WHERE am.module_code LIKE 'ADMIN%'
              AND rp.is_active = 1
        )
      )
  AND NOT EXISTS (
        SELECT 1
        FROM dbo.RBAC_RolePermission AS existing
        WHERE existing.role_id = r.role_id
          AND existing.module_id = m.module_id
          AND existing.permission_id = p.permission_id
    );
