// The YAML language server's own service (Red Hat's yaml-language-server, the
// one VS Code uses), without its server: hover help, completion and problems
// from the installation's schema. It runs in a web worker on the page, so the
// editor needs no process and no port of its own. What it says is help only;
// the admin service checks the file again before anything is saved.
import { getLanguageService } from "yaml-language-server/out/src/languageservice/yamlLanguageService.js";
import { TextDocument } from "vscode-languageserver-textdocument";

const URI = "file:///torhaus.yaml";
const SCHEMA_URI = "urn:torhaus:config";

export function createService(schema) {
  const text = JSON.stringify(schema);
  const ls = getLanguageService({
    // Only the one schema is ever asked for; nothing is fetched from anywhere.
    schemaRequestService: (uri) => (uri === SCHEMA_URI ? Promise.resolve(text) : Promise.reject(new Error("not offered: " + uri))),
    workspaceContext: { resolveRelativePath: (path, resource) => new URL(path, resource).href },
    clientCapabilities: { textDocument: { completion: { completionItem: { snippetSupport: false, documentationFormat: ["markdown"] } }, hover: { contentFormat: ["markdown"] } } },
  });
  ls.configure({
    validate: true,
    hover: true,
    completion: true,
    format: false,
    isKubernetes: false,
    schemas: [{ uri: SCHEMA_URI, fileMatch: ["*"], schema }],
  });
  let version = 0;
  const doc = (t) => TextDocument.create(URI, "yaml", ++version, t);
  return {
    async validate(t) {
      return ls.doValidation(doc(t), false);
    },
    async hover(t, position) {
      const h = await ls.doHover(doc(t), position);
      if (h?.contents?.value != null) h.contents.value = ownWords(h.contents.value);
      return h;
    },
    async complete(t, position) {
      return ls.doComplete(doc(t), position, false);
    },
  };
}

// The service heads every hover with the title of the whole file, ends it
// with a link to the schema, and escapes the description's Markdown. Only the
// setting's own words are worth the space.
export function ownWords(md) {
  return md
    .split("\n")
    .filter((l) => !/^#{1,6} /.test(l) && !/^Source: /.test(l))
    .join("\n")
    .replace(/\\([`*_[\]()#>-])/g, "$1")
    .trim();
}
