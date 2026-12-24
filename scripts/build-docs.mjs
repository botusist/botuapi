import { copyFile, mkdir } from "node:fs/promises";
import { join } from "node:path";

const source = join("node_modules", "swagger-ui-dist");
const destination = join("internal", "apidocs", "dist", "vendor");

await mkdir(destination, { recursive: true });
for (const file of ["swagger-ui.css", "swagger-ui-bundle.js", "swagger-ui-standalone-preset.js"]) {
  await copyFile(join(source, file), join(destination, file));
}

console.log("Swagger UI assets copied to internal/apidocs/dist/vendor");
