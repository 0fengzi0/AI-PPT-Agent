import test from 'node:test';
import assert from 'node:assert/strict';
import {newTaskLimits,retryConfirmationRequired,DEFAULT_MAX_RETRIES,MAX_TASK_RETRIES} from '../../.local/test-modules/task-retry.cjs';

test('ordinary stopped tasks can retry without unknown-outcome confirmation',()=>{
 for(const status of ['failed','cancelled','interrupted'])for(const steps of [undefined,[],[{status:'failed'}],[{status:'succeeded'},{status:'pending'}]])assert.equal(retryConfirmationRequired({status,steps}),false);
});

test('an unknown step requires explicit confirmation even when other checkpoints succeeded',()=>{
 const task={status:'interrupted',steps:[{status:'succeeded',cacheHit:true},{status:'outcome_unknown'}]};
 assert.equal(retryConfirmationRequired(task),true);task.steps[1].status='succeeded';assert.equal(retryConfirmationRequired(task),false);
});

test('new task retry defaults are bounded and preserve workflow allowances',()=>{
 assert.equal(DEFAULT_MAX_RETRIES,3);assert.equal(MAX_TASK_RETRIES,10);
 assert.deepEqual(newTaskLimits(3,0),{maxRequests:3,maxImages:0,maxRetries:3});
 for(const pages of [1,18,100])assert.deepEqual(newTaskLimits(pages*4+3,pages),{maxRequests:pages*4+3,maxImages:pages,maxRetries:3});
});
