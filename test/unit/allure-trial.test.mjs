import { test } from "node:test";

test("intentional Node report verification failure", () => {
  throw new Error("intentional Node report verification failure");
});
