import test from 'node:test';
import assert from 'node:assert/strict';
import {validateReviewInput} from '../src/lib/review.ts';
const base = {language:'python',source_code:'print(1)',explanation_language:'english',consent_external_ai:true,verify_fix:false,verification_cases:[]};
test('cloud review consent is separate and requires verification cases',()=>{
  assert.notEqual(validateReviewInput({...base,cloud_execution_consent:true}),'');
  const verification={...base,verify_fix:true,verification_cases:[{stdin:'',expected_stdout:'1\n'}]};
  assert.equal(validateReviewInput(verification),'');
  assert.equal(validateReviewInput({...verification,cloud_execution_consent:true}),'');
  assert.notEqual(validateReviewInput({...verification,cloud_execution_consent:true,consent_external_ai:false}),'');
});
