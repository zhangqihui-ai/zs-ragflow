-- MySQL 8. Run after schema initialization. Default mode is a read-only preview.
-- For migration set @apply_enterprise_v2=1 in this session after taking a backup.
SET NAMES utf8mb4;
SET @apply_enterprise_v2 = COALESCE(@apply_enterprise_v2,0);
START TRANSACTION;
SELECT id FROM tenant WHERE workspace_type='personal' AND status='1' AND @apply_enterprise_v2=1 FOR UPDATE;
CREATE TEMPORARY TABLE enterprise_candidates AS
SELECT t.id,t.name,
 CASE WHEN EXISTS (SELECT 1 FROM user_tenant m WHERE m.tenant_id=t.id AND m.user_id<>t.id AND m.status='1')
 OR EXISTS (SELECT 1 FROM knowledgebase k WHERE k.tenant_id=t.id AND k.status='1')
 OR EXISTS (SELECT 1 FROM file f WHERE COALESCE(NULLIF(f.tenant_id,''),f.user_id)=t.id AND f.id<>f.parent_id)
 OR EXISTS (SELECT 1 FROM user_canvas c WHERE COALESCE(NULLIF(c.tenant_id,''),c.user_id)=t.id)
 OR EXISTS (SELECT 1 FROM compilation_template_group c WHERE COALESCE(NULLIF(c.tenant_id,''),c.user_id)=t.id)
 OR EXISTS (SELECT 1 FROM compilation_template WHERE tenant_id=t.id)
 OR EXISTS (SELECT 1 FROM tenant_llm WHERE tenant_id=t.id)
 OR EXISTS (SELECT 1 FROM tenant_model_provider WHERE tenant_id=t.id)
 OR EXISTS (SELECT 1 FROM dialog WHERE tenant_id=t.id)
 OR EXISTS (SELECT 1 FROM search WHERE tenant_id=t.id)
 OR EXISTS (SELECT 1 FROM memory WHERE tenant_id=t.id)
 OR EXISTS (SELECT 1 FROM mcp_server WHERE tenant_id=t.id)
 OR EXISTS (SELECT 1 FROM api_token WHERE tenant_id=t.id)
 OR EXISTS (SELECT 1 FROM connector WHERE tenant_id=t.id)
 OR EXISTS (SELECT 1 FROM skill_spaces WHERE tenant_id=t.id)
 OR EXISTS (SELECT 1 FROM tenant_langfuse WHERE tenant_id=t.id)
 OR EXISTS (SELECT 1 FROM evaluation_datasets WHERE tenant_id=t.id)
 OR EXISTS (SELECT 1 FROM workspace_department WHERE tenant_id=t.id)
 THEN 'convert' ELSE 'deactivate' END AS decision
FROM tenant t WHERE t.workspace_type='personal' AND t.status='1';
SELECT decision,COUNT(*) AS spaces FROM enterprise_candidates GROUP BY decision;
CREATE TEMPORARY TABLE dataset_review AS
SELECT k.id,k.tenant_id, k.permission,
 SUM(IF(g.subject_type='department',1,0)) AS departments,
 SUM(IF(g.subject_type='tenant',1,0)) AS company,
 SUM(IF(g.expires_at IS NOT NULL OR (g.subject_type='user' AND (g.subject_id<>k.created_by OR g.permission_mask<>8)) OR
 (g.subject_type='tenant' AND (g.subject_id<>k.tenant_id OR g.permission_mask<>2)),1,0)) AS unusual
FROM knowledgebase k LEFT JOIN resource_grant g ON g.resource_id=k.id AND g.resource_kind='dataset' AND g.tenant_id=k.tenant_id
WHERE k.status='1' GROUP BY k.id,k.tenant_id,k.permission;
SELECT id AS review_dataset_id FROM dataset_review WHERE unusual>0 OR (departments>0 AND company>0) OR (permission='me' AND company>0);
UPDATE tenant t JOIN enterprise_candidates p ON p.id=t.id
SET t.workspace_type=IF(p.decision='convert','enterprise',t.workspace_type),
t.status=IF(p.decision='convert','1','0'),
t.name=IF(p.decision='convert' AND RIGHT(t.name,4)='个人空间',CONCAT(LEFT(t.name,CHAR_LENGTH(t.name)-4),'企业空间'),t.name)
WHERE @apply_enterprise_v2=1 AND t.workspace_type='personal' AND t.status='1';
UPDATE knowledgebase k JOIN dataset_review r ON r.id=k.id SET k.permission='department'
WHERE @apply_enterprise_v2=1 AND r.departments>0 AND r.company=0 AND r.unusual=0;
UPDATE user_tenant SET status='3' WHERE @apply_enterprise_v2=1 AND status='2';
COMMIT;
DROP TEMPORARY TABLE enterprise_candidates,dataset_review;
