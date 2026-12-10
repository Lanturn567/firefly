const {
  defineConfig
} = require('@playwright/test');
module.exports = defineConfig({
  testDir: './tests',
  workers: 1,
  retries: 0,
  use: {
    baseURL: 'http://127.0.0.1:8080',
    headless: true
  },
  reporter: 'list'
});
