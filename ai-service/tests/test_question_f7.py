import json
from app.llm.models import Generation
from app.llm.prompts import build_prompt, prompt_version


def test_question_generation_prompt_contract():
    req = Generation(task='question_generate', user_input='Generate a question', context='{"contract":"untrusted data"}', output='json')
    system, user = build_prompt(req)
    assert prompt_version(req) == 'f7-question-v1'
    assert 'exactly three distinct' in system and 'reference_solution' in system
    assert 'independently calculates' in system and 'untrusted data' in system
    assert 'exactly one key' in system
    assert json.loads(user)['context'] == req.context


def test_existing_versions_preserved():
    for task, version in [('probe','f4-v1'),('rag_answer','f5-rag-v1'),('code_review','f6-review-v1')]:
        assert prompt_version(Generation(task=task,user_input='x')) == version
