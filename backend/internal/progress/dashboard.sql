WITH bounds AS (
 SELECT $1::text::uuid AS uid, $3::text AS lang, now() AS until_at,
 (date_trunc('day', now() AT TIME ZONE 'UTC') - make_interval(days => $2::int - 1)) AT TIME ZONE 'UTC' AS since_at
),
-- Only F8-managed final submissions. Infrastructure failures are separate from assessed skills.
outcomes AS MATERIALIZED (
 SELECT b.id,b.question_id,b.completed_at,b.status,b.verdict,s.mode,s.hints_used,q.topic,q.difficulty,l.slug AS language
 FROM bounds p JOIN submissions b ON b.user_id=p.uid
 JOIN practice_sessions s ON s.id=b.session_id AND s.user_id=b.user_id AND s.question_id=b.question_id AND s.f8_managed
 JOIN questions q ON q.id=b.question_id AND q.requested_by=b.user_id
 JOIN programming_languages l ON l.id=q.language_id
 WHERE b.completed_at>=p.since_at AND b.completed_at<=p.until_at AND b.status IN ('completed','failed')
 AND (p.lang='all' OR l.slug=p.lang) AND l.slug IN ('python','go','javascript')
), graded AS MATERIALIZED (SELECT * FROM outcomes WHERE status='completed'),
started_sessions AS (
 SELECT s.mode,s.hints_used,CASE WHEN s.status='active' AND s.expires_at<=p.until_at THEN 'expired' ELSE s.status END AS status
 FROM bounds p JOIN practice_sessions s ON s.user_id=p.uid AND s.f8_managed
 JOIN questions q ON q.id=s.question_id AND q.requested_by=s.user_id JOIN programming_languages l ON l.id=q.language_id
 WHERE s.started_at>=p.since_at AND s.started_at<=p.until_at AND (p.lang='all' OR l.slug=p.lang) AND l.slug IN ('python','go','javascript')
), topic_counts AS (
 SELECT language,topic,count(*) AS attempts,count(*) FILTER(WHERE verdict='accepted') AS accepted,
 count(*) FILTER(WHERE mode='strict') AS independent_attempts,count(*) FILTER(WHERE mode='strict' AND verdict='accepted') AS independent_accepted,
 count(*) FILTER(WHERE mode='guided') AS guided_attempts,count(*) FILTER(WHERE mode='guided' AND verdict='accepted') AS guided_accepted,
 count(*) FILTER(WHERE hints_used>0) AS hinted_attempts,max(completed_at) AS last_practiced_at
 FROM graded GROUP BY language,topic
), topics AS (
 SELECT *,round(100.0*accepted/attempts,2) AS acceptance_rate,
 CASE WHEN independent_attempts>=3 THEN round(100.0*independent_accepted/independent_attempts,2) END AS mastery_score,
 CASE WHEN independent_attempts<3 THEN 'insufficient_data' WHEN 100*independent_accepted<60*independent_attempts THEN 'needs_practice'
 WHEN 100*independent_accepted<80*independent_attempts THEN 'developing' ELSE 'strong' END AS level
 FROM topic_counts
), days AS (
 SELECT (p.since_at AT TIME ZONE 'UTC')::date + n AS day FROM bounds p CROSS JOIN generate_series(0,$2::int-1) n
), daily_counts AS (
 SELECT (completed_at AT TIME ZONE 'UTC')::date AS day,count(*) AS attempts,count(*) FILTER(WHERE verdict='accepted') AS accepted,
 count(*) FILTER(WHERE mode='strict') AS independent_attempts,count(*) FILTER(WHERE mode='guided') AS guided_attempts FROM graded GROUP BY 1
), daily AS (
 SELECT d.day,coalesce(c.attempts,0) AS attempts,coalesce(c.accepted,0) AS accepted,coalesce(c.independent_attempts,0) AS independent_attempts,
 coalesce(c.guided_attempts,0) AS guided_attempts FROM days d LEFT JOIN daily_counts c USING(day)
), mistake_counts AS (
 SELECT language,topic,verdict,count(*) AS occurrences,min(completed_at) AS first_seen_at,max(completed_at) AS last_seen_at
 FROM graded WHERE verdict<>'accepted' GROUP BY language,topic,verdict
), mistakes AS (
 SELECT m.*,CASE WHEN n.id IS NULL OR m.last_seen_at>n.last_seen_at OR m.occurrences>n.occurrence_count THEN 'active' ELSE n.status END AS status,
 CASE WHEN m.verdict='wrong_answer' THEN 'Check edge cases and trace the algorithm manually.'
 WHEN m.verdict='compilation_error' THEN 'Review syntax, types, and compiler diagnostics.'
 WHEN m.verdict='runtime_error' THEN 'Check input assumptions, bounds, and error handling.'
 WHEN m.verdict='time_limit_exceeded' THEN 'Review loop complexity and termination.'
 WHEN m.verdict='memory_limit_exceeded' THEN 'Review allocation sizes and auxiliary data structures.' ELSE 'Inspect the execution result.' END AS practice_tip
 FROM mistake_counts m JOIN programming_languages l ON l.slug=m.language CROSS JOIN bounds p
 LEFT JOIN mistake_notebook n ON n.user_id=p.uid AND n.language_id=l.id AND n.mistake_key='f10:'||m.topic||':'||m.verdict
), reviews AS MATERIALIZED (
 SELECT r.id,r.quality_score FROM bounds p JOIN code_reviews r ON r.user_id=p.uid JOIN programming_languages l ON l.id=r.language_id
 WHERE r.status='completed' AND r.completed_at>=p.since_at AND r.completed_at<=p.until_at AND (p.lang='all' OR l.slug=p.lang) AND l.slug IN ('python','go','javascript')
), findings AS (
 SELECT f.category,count(*) AS findings,count(DISTINCT f.review_id) AS reviews FROM reviews r JOIN review_findings f ON f.review_id=r.id GROUP BY f.category
), mentor AS (
 SELECT t.kind,count(*) AS turns FROM bounds p JOIN mentor_turns t ON t.user_id=p.uid JOIN programming_languages l ON l.id=t.language_id
 WHERE t.status='completed' AND t.completed_at>=p.since_at AND t.completed_at<=p.until_at AND (p.lang='all' OR l.slug=p.lang) AND l.slug IN ('python','go','javascript') GROUP BY t.kind
), usage AS (
 SELECT count(*) AS attempts,count(*) FILTER(WHERE u.status='success') AS successful_attempts,count(*) FILTER(WHERE u.total_tokens IS NULL) AS unknown_total_attempts,
 count(*) FILTER(WHERE u.input_tokens IS NULL) AS unknown_input_attempts,count(*) FILTER(WHERE u.output_tokens IS NULL) AS unknown_output_attempts,
 coalesce(sum(u.input_tokens),0) AS known_input_tokens,coalesce(sum(u.output_tokens),0) AS known_output_tokens,coalesce(sum(u.total_tokens),0) AS known_total_tokens
 FROM bounds p JOIN llm_usage_attempts u ON u.user_id=p.uid WHERE u.created_at>=p.since_at AND u.created_at<=p.until_at
)
SELECT jsonb_build_object(
 'window',jsonb_build_object('days',$2::int,'language',p.lang,'timezone','UTC','from',p.since_at,'as_of',p.until_at),
 'summary',(SELECT jsonb_build_object('graded_attempts',count(*),'accepted_attempts',count(*) FILTER(WHERE verdict='accepted'),
 'acceptance_rate',round(100.0*count(*) FILTER(WHERE verdict='accepted')/nullif(count(*),0),2),
 'independent_attempts',count(*) FILTER(WHERE mode='strict'),'independent_accepted',count(*) FILTER(WHERE mode='strict' AND verdict='accepted'),
 'guided_attempts',count(*) FILTER(WHERE mode='guided'),'guided_accepted',count(*) FILTER(WHERE mode='guided' AND verdict='accepted'),
 'hinted_attempts',count(*) FILTER(WHERE hints_used>0),'unique_accepted_questions',(SELECT count(DISTINCT g.question_id) FROM graded g WHERE g.verdict='accepted'),
 'grading_failures',(SELECT count(*) FROM outcomes WHERE status='failed')) FROM graded),
 'sessions_started',(SELECT jsonb_build_object('total',count(*),'guided',count(*) FILTER(WHERE mode='guided'),'strict',count(*) FILTER(WHERE mode='strict'),
 'active',count(*) FILTER(WHERE status='active'),'submitted',count(*) FILTER(WHERE status='submitted'),'abandoned',count(*) FILTER(WHERE status='abandoned'),'expired',count(*) FILTER(WHERE status='expired'),
 'hints_used',coalesce(sum(hints_used),0)) FROM started_sessions),
 'topics',coalesce((SELECT jsonb_agg(to_jsonb(t) ORDER BY t.language,t.topic) FROM topics t),'[]'::jsonb),
 'weak_topics',coalesce((SELECT jsonb_agg(to_jsonb(t) ORDER BY t.mastery_score,t.independent_attempts DESC,t.language,t.topic) FROM (SELECT * FROM topics WHERE level='needs_practice' ORDER BY mastery_score,independent_attempts DESC,language,topic LIMIT 10)t),'[]'::jsonb),
 'difficulty',coalesce((SELECT jsonb_agg(to_jsonb(d) ORDER BY d.difficulty) FROM (SELECT difficulty,count(*) AS attempts,count(*) FILTER(WHERE verdict='accepted') AS accepted FROM graded GROUP BY difficulty)d),'[]'::jsonb),
 'daily',coalesce((SELECT jsonb_agg(to_jsonb(d) ORDER BY d.day) FROM daily d),'[]'::jsonb),
 'mistakes',coalesce((SELECT jsonb_agg(to_jsonb(m) ORDER BY m.occurrences DESC,m.last_seen_at DESC,m.language,m.topic,m.verdict) FROM (SELECT * FROM mistakes ORDER BY occurrences DESC,last_seen_at DESC,language,topic,verdict LIMIT 100)m),'[]'::jsonb),
 'mistake_groups',(SELECT count(*) FROM mistakes),
 'reviews',jsonb_build_object('completed',(SELECT count(*) FROM reviews),'scored',(SELECT count(quality_score) FROM reviews),'average_ai_quality_score',(SELECT round(avg(quality_score),2) FROM reviews),
 'finding_categories',coalesce((SELECT jsonb_agg(to_jsonb(f) ORDER BY f.findings DESC,f.category) FROM findings f),'[]'::jsonb),
 'verified_suggestions',(SELECT count(*) FROM reviews r JOIN review_suggestions s ON s.review_id=r.id WHERE s.verification_status='passed')),
 'mentor_turns',coalesce((SELECT jsonb_agg(to_jsonb(m) ORDER BY m.kind) FROM mentor m),'[]'::jsonb),
 'llm_usage',(SELECT to_jsonb(u)||jsonb_build_object('scope','all_languages','usage_complete',u.unknown_total_attempts=0) FROM usage u)
) FROM bounds p
WHERE NOT EXISTS(SELECT 1 FROM practice_sessions s WHERE s.user_id=p.uid AND s.mode='strict' AND s.status='active' AND (s.expires_at IS NULL OR s.expires_at>p.until_at));
