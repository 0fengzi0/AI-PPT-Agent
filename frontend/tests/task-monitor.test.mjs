import test from 'node:test';
import assert from 'node:assert/strict';
import {TaskMonitor,taskOutcome} from '../../.local/test-modules/task-monitor.cjs';

const task=(id,status,projectId='project')=>({id,projectId,kind:'reference',status});

test('opening completed history does not notify, an observed running task notifies once',()=>{
 const monitor=new TaskMonitor();
 assert.deepEqual(monitor.update([task('old','succeeded'),task('new','running')]),[]);
 assert.deepEqual(monitor.update([task('old','succeeded'),task('new','succeeded')]),[task('new','succeeded')]);
 assert.deepEqual(monitor.update([task('new','succeeded')]),[]);
 assert.deepEqual(monitor.pendingProjects(),[]);
});

test('a task started by the app is observed even when it finishes before the first poll',()=>{
 const monitor=new TaskMonitor();monitor.track(task('fast','queued'));
 assert.deepEqual(monitor.update([task('fast','succeeded')]),[task('fast','succeeded')]);
});

test('an explicit retry rearms completion and keeps projects independent',()=>{
 const monitor=new TaskMonitor();monitor.track(task('retry','queued','one'));monitor.track(task('other','running','two'));
 assert.deepEqual(monitor.update([task('retry','failed','one')]),[task('retry','failed','one')]);
 assert.deepEqual(monitor.pendingProjects(),['two']);
 monitor.track(task('retry','queued','one'));
 assert.deepEqual(monitor.update([task('retry','succeeded','one')]),[task('retry','succeeded','one')]);
 assert.deepEqual(monitor.pendingProjects(),['two']);monitor.forgetProject('two');assert.deepEqual(monitor.pendingProjects(),[]);
});

test('completion and failure notices describe the next useful action',()=>{
 assert.deepEqual(taskOutcome(task('done','succeeded')),{message:'参考图生成已完成',error:false,action:'查看结果'});
 assert.deepEqual(taskOutcome(task('failed','failed')),{message:'参考图生成未完成，可重试未完成步骤',error:true,action:'查看任务'});
});

test('review task notifications identify AI current-page review',()=>{
 const review={...task('review','succeeded'),kind:'review'};
 assert.deepEqual(taskOutcome(review),{message:'AI 当前页质检已完成',error:false,action:'查看结果'});
 assert.deepEqual(taskOutcome({...review,status:'failed'}),{message:'AI 当前页质检未完成，可重试未完成步骤',error:true,action:'查看任务'});
});
