CREATE FUNCTION apex_membership(actor uuid, selected text, mode text)
RETURNS TABLE(organization_id uuid,role_name text,client_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path=pg_catalog,public AS $$
 SELECT m.organization_id,r.name,c.id FROM public.organization_members m
 JOIN public.profiles p ON p.id=m.user_id AND p.is_active
 JOIN public.organizations o ON o.id=m.organization_id AND o.trading_mode=mode
 JOIN public.roles r ON r.id=m.role_id
 LEFT JOIN public.clients c ON r.name='client' AND c.user_id=m.user_id
  AND c.organization_id=m.organization_id AND c.status='ACTIVE'
 WHERE m.user_id=actor AND m.is_active AND (selected='' OR m.organization_id::text=selected)
 ORDER BY m.organization_id,c.id LIMIT 1
$$;
REVOKE ALL ON FUNCTION apex_membership(uuid,text,text) FROM PUBLIC;
ALTER TABLE account_permissions ADD COLUMN operator_paused boolean NOT NULL DEFAULT false;
CREATE POLICY client_credential_owner ON encrypted_exchange_credentials
 USING (organization_id=app_current_org_id() AND app_owns_client_account(client_account_id));
CREATE POLICY client_connection_owner ON account_exchange_connections
 USING (organization_id=app_current_org_id() AND app_owns_client_account(client_account_id));
DO $$
DECLARE browser text;
BEGIN
 FOR browser IN SELECT rolname FROM pg_roles WHERE rolname IN ('anon','authenticated') LOOP
  EXECUTE format('REVOKE ALL ON encrypted_exchange_credentials,master_exchange_connections,account_permissions,account_exchange_connections,execution_jobs FROM %I',browser);
 END LOOP;
END $$;
REVOKE EXECUTE ON FUNCTION app_list_active_master_connections() FROM PUBLIC;
