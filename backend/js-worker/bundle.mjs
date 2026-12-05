import { mkdir, writeFile } from 'node:fs/promises';
import { build } from 'esbuild';
import manifest from './package.json' with { type: 'json' };

const out = new URL('./bundled/', import.meta.url);
const commonJs = new Set(['lodash', 'papaparse', 'semver']);
await mkdir(out, { recursive: true });

for (const name of Object.keys(manifest.dependencies)) {
  const specifier = JSON.stringify(name);
  const upstream = await import(name);
  const exports = [
    `export * from ${specifier};`,
    ...('default' in upstream ? [`export { default } from ${specifier};`] : []),
  ];

  // These CommonJS packages expose their methods on module.exports. Publish
  // the same functions as ESM named exports alongside the upstream default.
  if (commonJs.has(name)) {
    exports[0] = `import upstream from ${specifier};`;
    for (const key of Object.keys(upstream.default).sort()) {
      if (/^[a-zA-Z_$][\w$]*$/.test(key) && key !== 'default') {
        exports.push(`const exported_${key} = upstream.${key}; export { exported_${key} as ${key} };`);
      }
    }
  }

  const bundle = await build({
    stdin: { contents: exports.join('\n'), resolveDir: import.meta.dirname },
    platform: 'browser',
    format: 'esm',
    target: 'es2023',
    bundle: true,
    minify: true,
    legalComments: 'eof',
    metafile: true,
    write: false,
  });
  if (Object.values(bundle.metafile.outputs).some((output) => output.imports.length)) {
    throw new Error(`Bundle for ${name} contains a runtime import`);
  }
  await writeFile(new URL(`${name}.js`, out), bundle.outputFiles[0].contents);
}

const sources = Object.keys(manifest.dependencies).map((name) => {
  const literal = JSON.stringify(name);
  return `    (${literal}, include_str!("${name}.js")),`;
});
await writeFile(new URL('modules.rs', out), `&[\n${sources.join('\n')}\n]\n`);
