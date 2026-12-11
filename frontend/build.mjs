import {build} from 'esbuild';
import {mkdir,copyFile} from 'node:fs/promises';
const appBuildVersion = process.env.APP_BUILD_VERSION ?? '';
const buildDefines = {__APP_BUILD_VERSION__: JSON.stringify(appBuildVersion)};
await mkdir('dist',{recursive:true});
await build({entryPoints:['src/main.ts','src/export-pptx/worker.ts'],bundle:true,outdir:'dist',entryNames:'[name]',format:'iife',platform:'browser',target:['es2022'],sourcemap:true,define:buildDefines});
await copyFile('index.html','dist/index.html');
await Promise.all([
  copyFile('../resources/brand/ai-ppt-agent-icon.svg','dist/app-icon.svg'),
  copyFile('../resources/brand/ai-ppt-agent.ico','dist/favicon.ico'),
  copyFile('src/export-pptx/animation-templates.LICENSE','dist/animation-templates.LICENSE'),
]);
await build({entryPoints:['src/export-pptx/compiler.ts','src/renderer/render.ts','src/scene/snapping.ts','src/scene/selection.ts','src/task-monitor.ts','src/task-retry.ts','src/skill-prompt-preview.ts'],bundle:true,outdir:'../.local/test-modules',entryNames:'[name]',outExtension:{'.js':'.cjs'},platform:'node',format:'cjs',packages:'bundle'});
await copyFile('node_modules/pdfjs-dist/build/pdf.worker.mjs','dist/pdf.worker.mjs');
