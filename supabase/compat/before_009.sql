-- 001 already creates execution_attempts. Supply the policy column before 009.
ALTER TABLE execution_attempts ADD COLUMN IF NOT EXISTS organization_id UUID REFERENCES organizations(id);
UPDATE execution_attempts a SET organization_id=j.organization_id FROM execution_jobs j
WHERE a.execution_job_id=j.id AND a.organization_id IS NULL;
