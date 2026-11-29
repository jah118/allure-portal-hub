export default {
  name: process.env.ALLURE_REPORT_NAME || "Allure Report",
  historyLimit: 10,
  allureService: { accessToken: process.env.ALLURE_TOKEN },
  plugins: { awesome: { options: { publish: true, reportLanguage: "en" } } },
};
