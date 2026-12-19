import { buildViewer } from "@locusipse/ui-framework/build";
await buildViewer({
  entry: "app.js",
  out: "../dist",
  globalName: "FormaViewer",
  script: "prototype.js",
});
