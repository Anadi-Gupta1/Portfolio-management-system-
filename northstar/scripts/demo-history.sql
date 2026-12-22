-- Optional synthetic history for the loopback demo. All records are scoped
-- to the seeded demo organization and keyed deterministically for repeat runs.
begin;
with samples as (
  select n::int, v::numeric as exit_price,
    date_trunc('day',now(),'Asia/Kolkata')-interval '1 day'*(21-n)+interval '10 hours' as bought_at
  from unnest(array[64400,66000,65180,66600,64570,67030,68020,67300,68500,67800,
                    69520,68100,70800,69900,67110,68850,70890,69710,71720,71020])
       with ordinality as item(v,n)
), orders as (
  select n, 'BUY' as side, 66000::numeric as price, bought_at as ts, 0.08::numeric as qty from samples
  union all
  select n, 'SELL', exit_price, bought_at+interval '2 hours', 0.08::numeric from samples
), scope as (
  select id from desk.organizations where id='00000000-0000-4000-8000-000000000001' and mode='demo'
), rows as (
  select o.*, s.id as org_id, '00000000-0000-4000-8000-000000000011'::uuid as account_id,
   md5('northstar-demo-command-'||side||n)::uuid as cmd_id,md5('northstar-demo-job-'||side||n)::uuid as job_id
  from orders o cross join scope s
), commands as (
  insert into desk.commands(org_id,id,created_by,idem_key,request,created_at)
  select org_id,cmd_id,'00000000-0000-4000-8000-000000000002',cmd_id,
    jsonb_build_object('pair','BTC/USDT','side',side,'strategy','historical-sample','fixture',true),ts
  from rows on conflict do nothing returning id
), jobs as (
  insert into desk.jobs(org_id,id,cmd_id,account_id,pair,strategy,side,order_type,sizing,requested,qty,reference_price,state,
       created_at,started_at,submitted_at,acknowledged_at,finished_at)
  select org_id,job_id,cmd_id,account_id,'BTC/USDT','historical-sample',side,'MARKET','fixed',qty,qty,price,'FILLED',
       ts,ts+interval '11 milliseconds',ts+interval '13 milliseconds',ts+interval '18 milliseconds',ts+interval '95 milliseconds'
  from rows join commands on commands.id=rows.cmd_id on conflict do nothing returning id
), venue as (
  insert into desk.venue_orders(org_id,job_id,account_id,qty,price,outcome,observed_at)
  select org_id,job_id,account_id,qty,price,'filled',ts+interval '92 milliseconds'
  from rows join jobs on jobs.id=rows.job_id returning job_id
), fills as (
  insert into desk.fills(org_id,job_id,account_id,sequence,qty,price,fee,realized,ts)
  select org_id,rows.job_id,account_id,1,qty,price,qty*price*0.001,
    case when side='SELL' then qty*(price*0.999-66000*1.001) else 0 end,ts+interval '92 milliseconds'
  from rows join venue on venue.job_id=rows.job_id returning org_id,account_id,realized
), effect as (
  select org_id,account_id,sum(realized) movement from fills group by 1,2
)
update desk.accounts a set balance=a.balance+effect.movement
from effect where (a.org_id,a.id)=(effect.org_id,effect.account_id);
commit;
