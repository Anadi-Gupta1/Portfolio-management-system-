begin;
insert into desk.organizations(id,name,mode) values ('00000000-0000-4000-8000-000000000001','Northstar Operations','demo');
insert into desk.memberships(org_id,user_id,role) values
 ('00000000-0000-4000-8000-000000000001','00000000-0000-4000-8000-000000000002','master'),
 ('00000000-0000-4000-8000-000000000001','00000000-0000-4000-8000-000000000003','client');
insert into desk.accounts(org_id,id,owner_id,name,venue,authorized,connected,balance,max_notional,multiplier,scenario)
select '00000000-0000-4000-8000-000000000001',
       ('00000000-0000-4000-8000-' || lpad(n::text,12,'0'))::uuid,
       case when n=11 then '00000000-0000-4000-8000-000000000003'::uuid end,
       name,case when n%2=0 then 'Meridian Paper' else 'Atlas Paper' end,
       true,n<>22,18500+900*n,case when n=18 then 250 else 10000 end,
       0.70+0.05*(n-11),
       case n when 15 then 'partial' when 17 then 'timeout' when 21 then 'reject' else 'normal' end
from unnest(array['Kavya Mehta','Arjun Rao','Sana Patel','Dev Kapoor','Mira Shah','Rohan Joshi',
'Nisha Iyer','Eshan Malik','Leena Desai','Aditya Nair','Tara Sen','Vikram Sethi'])
with ordinality as u(name,idx)
cross join lateral (select idx+10 as n) a;
commit;
