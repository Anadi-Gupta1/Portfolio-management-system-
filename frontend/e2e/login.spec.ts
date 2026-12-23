import {expect,test} from '@playwright/test';

for(const role of ['master_trader','client']){
 test('Supabase password and existing TOTP fixture · '+role,async({page})=>{
  if(role==='client') await page.setViewportSize({width:390,height:844});
  const user={id:'11111111-1111-4111-8111-111111111111',email:'fixture@example.invalid',role:'authenticated',
    factors:[{id:'factor-1',factor_type:'totp',status:'verified'}]};
  const session=(aal:string)=>{
    const expires=Math.floor(Date.now()/1000)+3600;
    const payload=Buffer.from(JSON.stringify({sub:user.id,aal,exp:expires})).toString('base64url');
    return {access_token:'eyJhbGciOiJIUzI1NiJ9.'+payload+'.YWJj',refresh_token:'fixture',expires_at:expires,expires_in:3600,token_type:'bearer',user};
  };
  let verified=false;
  await page.routeWebSocket('**/ws',socket=>socket.onMessage(()=>{}));
  await page.route('**/auth/v1/**',async route=>{
    const path=new URL(route.request().url()).pathname;
    if(path.endsWith('/token'))return route.fulfill({json:session('aal1')});
    if(path.endsWith('/user'))return route.fulfill({json:user});
    if(path.endsWith('/challenge'))return route.fulfill({json:{id:'fixture-challenge',type:'totp'}});
    if(path.endsWith('/verify')){
      verified=route.request().postDataJSON().code==='123456';
      return route.fulfill({json:session('aal2')});
    }
    await route.abort();
  });
  await page.route('**/api/v1/**',async route=>{
    const path=new URL(route.request().url()).pathname;
    if(path.endsWith('/auth/me')){
      expect(verified).toBe(true);
      const token=route.request().headers().authorization.split('.')[1];
      expect(JSON.parse(Buffer.from(token,'base64url').toString()).aal).toBe('aal2');
      return route.fulfill({json:{success:true,data:{user_id:user.id,email:user.email,role,org_id:'fixture',client_id:role==='client'?'client-1':'',trading_mode:'PAPER'}}});
    }
    await route.fulfill({json:{success:true,data:[]}});
  });
  await page.goto('/login');
  await page.locator('[name=email]').fill(user.email);
  await page.locator('[name=password]').fill('fixture-only');
  await page.getByRole('button',{name:'Sign in'}).click();
  await page.locator('[name=code]').fill('123456');
  await page.getByRole('button',{name:'Verify and continue'}).click();
  await expect(page).toHaveURL('http://127.0.0.1:43820/');
  expect(verified).toBe(true);
  if(role==='client')await expect(page.locator('a[href="/copy-monitor"]')).toHaveCount(0);
  else await expect(page.locator('a[href="/copy-monitor"]:visible')).toHaveCount(1);
  expect(await page.evaluate(()=>Object.values(localStorage).join(''))).not.toContain('access_token');
 });
}
