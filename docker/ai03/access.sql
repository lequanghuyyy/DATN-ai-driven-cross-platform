-- Only the opt-in local stack runs this after migrations. No accounts, shops
-- or credentials are created here. Never restore or elevate an existing grant.
\getenv grant_single_admin AI03_GRANT_SINGLE_ADMIN
\if :grant_single_admin
BEGIN;
SET LOCAL lock_timeout = '5s';
LOCK TABLE shops, users IN SHARE MODE;
INSERT INTO onboarding_shop_memberships (shop_id, user_id, can_manage)
SELECT s.id, u.id, true
FROM shops s CROSS JOIN users u
WHERE u.is_active AND u.role = 'ADMIN'
  AND (SELECT count(*) FROM shops) = 1
  AND (SELECT count(*) FROM users WHERE is_active AND role = 'ADMIN') = 1
ON CONFLICT (shop_id, user_id) DO NOTHING;
COMMIT;
\endif
SELECT count(*) AS shops,
       (SELECT count(*) FROM users WHERE is_active AND role = 'ADMIN') AS active_admins,
       (SELECT count(*) FROM onboarding_shop_memberships m JOIN users u ON u.id = m.user_id
        WHERE m.can_manage AND m.revoked_at IS NULL AND u.is_active AND u.role = 'ADMIN') AS managers
FROM shops;
