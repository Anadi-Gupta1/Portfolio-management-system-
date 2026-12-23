import {defineConfig} from '@playwright/test';
export default defineConfig({
 testDir:'e2e',
 timeout:15000,
 use:{baseURL:'http://127.0.0.1:43820'},
 webServer:{command:'npm run dev -- --host 127.0.0.1 --port 43820 --strictPort',url:'http://127.0.0.1:43820',reuseExistingServer:false,
 env:{VITE_SUPABASE_URL:'http://127.0.0.1:43820',VITE_SUPABASE_PUBLISHABLE_KEY:'fixture',VITE_API_BASE_URL:'/api/v1',VITE_WS_URL:'ws://127.0.0.1:43820/ws'}},
});
