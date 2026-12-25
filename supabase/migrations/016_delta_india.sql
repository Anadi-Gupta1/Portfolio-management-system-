-- Delta India is a futures client only. No changes to master connections.
INSERT INTO public.exchanges(code,name,base_rest_url,docs_url,adapter_status,is_enabled)
VALUES ('delta_india','Delta Exchange India','https://api.india.delta.exchange','https://docs.delta.exchange/','PREPARED_UNVERIFIED',true)
ON CONFLICT(code) DO NOTHING;
INSERT INTO public.exchange_capabilities(exchange_id,supports_futures,supports_reduce_only,supports_client_order_id,notes)
SELECT id,true,true,true,'Client only. Linear perpetual contracts. Live qualification pending.'
FROM public.exchanges WHERE code='delta_india' ON CONFLICT(exchange_id) DO NOTHING;
