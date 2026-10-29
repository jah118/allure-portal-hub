// shortcut: upstream browser assets embed DOMPurify 3.4.16; upgrade Allure when upstream rebuilds them.
export default {
  name: process.env.ALLURE_REPORT_NAME || "Allure Report",
  historyLimit: 10,
  allureService: { accessToken: process.env.ALLURE_TOKEN },
  plugins: { awesome: { options: { publish: true, reportLanguage: "en" } } },
};
