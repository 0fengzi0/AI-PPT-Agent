import {compilePPTX} from './compiler';
self.onmessage=async(e:MessageEvent)=>{try{const bytes=await compilePPTX(e.data.deck,e.data.assets);(self as unknown as Worker).postMessage({bytes},[bytes.buffer]);}catch(error){self.postMessage({error:String(error)});}};
