// Local acceptance helper. Run frontend build first; NODE_PATH may point to
// the bundled Playwright dependency. No API connections or keys are read.
const fs = require("node:fs/promises");
const path = require("node:path");
const {pathToFileURL} = require("node:url");
const {chromium} = require("playwright");
const {slideDocument, portableHTML} = require("../.local/test-modules/render.cjs");

(async () => {
  const [deckFile, projectDirectory, outputDirectory] = process.argv.slice(2);
  if (!outputDirectory) throw Error("Usage: node scripts/render-review.cjs deck.json project-directory output-directory");
  const deck = JSON.parse(await fs.readFile(deckFile, "utf8"));
  await fs.mkdir(outputDirectory, {recursive:true});
  const assets = {};
  for (const asset of deck.assets) assets[asset.id] = "data:"+asset.mime+";base64,"+(await fs.readFile(path.join(projectDirectory,asset.path))).toString("base64");
  const browser = await chromium.launch({headless:true, ...(process.env.REVIEW_BROWSER_PATH?{executablePath:process.env.REVIEW_BROWSER_PATH}:{})});
  const context = await browser.newContext({viewport:{width:deck.canvas.widthPx,height:deck.canvas.heightPx}});
  const page = await context.newPage();
  const results=[];
  try {
    for (let i=0;i<deck.slides.length;i++) {
      const stem="slide-"+String(i+1).padStart(2,"0");
      const file=path.resolve(outputDirectory,stem+".html");
      await fs.writeFile(file,slideDocument(deck.slides[i],deck,assets,i));
      await page.goto(pathToFileURL(file).href);
      await page.evaluate(async()=>{await document.fonts.ready;await Promise.all([...document.images].map(im=>im.decode()))});
      const overflow=await page.evaluate(()=>[...document.querySelectorAll("[data-node]")].flatMap(el=>{
        if (!el.textContent.trim() || el.querySelector("svg")) return [];
        const inner=el.firstElementChild, r=el.getBoundingClientRect(),c=inner?.getBoundingClientRect();
        return el.scrollHeight>el.clientHeight+2 || el.scrollWidth>el.clientWidth+2 || (c && c.bottom>r.bottom+2) ? [{node:el.dataset.node,text:el.textContent.slice(0,80),height:el.scrollHeight,box:el.clientHeight}] : [];
      }));
      await page.screenshot({path:path.join(outputDirectory,stem+".png")});
      results.push({page:i+1,title:deck.slides[i].title,overflow});
    }
    await fs.writeFile(path.join(outputDirectory,"html-report.json"),JSON.stringify({pages:results,visualReview:"unchecked"},null,2));
    await fs.writeFile(path.join(outputDirectory,"presentation.html"),portableHTML(deck,assets));
    for (let offset=0;offset<deck.slides.length;offset+=6) {
      const sheet=path.resolve(outputDirectory,"contact-"+String(offset/6+1)+".html");
      await fs.writeFile(sheet,`<!doctype html><style>body{margin:0;background:#dae0e9;font:18px sans-serif;display:grid;grid-template-columns:repeat(2,800px);gap:14px;padding:14px}figure{margin:0}img{width:800px;display:block}figcaption{padding:7px}</style>`+deck.slides.slice(offset,offset+6).map((s,j)=>`<figure><img src="slide-${String(offset+j+1).padStart(2,"0")}.png"><figcaption>${offset+j+1}</figcaption></figure>`).join(""));
      await page.setViewportSize({width:1642,height:1520});
      await page.goto(pathToFileURL(sheet).href);
      await page.screenshot({path:path.join(outputDirectory,"contact-"+String(offset/6+1)+".png"),fullPage:true});
    }
  } finally { await browser.close() }
  console.log(JSON.stringify({pages:results.length,overflow:results.filter(p=>p.overflow.length),directory:outputDirectory}));
})().catch(err=>{console.error(err);process.exitCode=1});
