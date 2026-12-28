const { defineConfig } = require("@playwright/test");
module.exports = defineConfig({
  testDir: "./tests-ui",
  use: { baseURL: "http://127.0.0.1:18750", headless:true },
  webServer: { command: "python3 -m http.server 18750 --bind 127.0.0.1 --directory www", url:"http://127.0.0.1:18750", reuseExistingServer:false },
  workers: 1,
  reporter: "line",
});
