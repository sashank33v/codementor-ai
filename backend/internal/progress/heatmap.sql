WITH bounds AS (
 SELECT $1::text::uuid AS uid, now() AS as_of,
 (now() AT TIME ZONE 'UTC')::date AS today
), days AS (
 SELECT p.today - n AS day FROM bounds p CROSS JOIN generate_series(0,364) n
), attempts AS (
 SELECT (b.completed_at AT TIME ZONE 'UTC')::date AS day,
 count(*) AS attempts, count(*) FILTER(WHERE b.verdict='accepted') AS accepted
 FROM bounds p JOIN submissions b ON b.user_id=p.uid
 JOIN practice_sessions s ON s.id=b.session_id AND s.user_id=b.user_id AND s.question_id=b.question_id AND s.f8_managed
 JOIN questions q ON q.id=b.question_id AND q.requested_by=b.user_id
 JOIN programming_languages l ON l.id=q.language_id
 WHERE b.status='completed' AND b.completed_at>=((p.today-364)::timestamp AT TIME ZONE 'UTC')
 AND b.completed_at<=p.as_of AND l.slug IN ('python','go','javascript')
 GROUP BY 1
), reviews AS (
 SELECT (r.completed_at AT TIME ZONE 'UTC')::date AS day,count(*) AS reviews
 FROM bounds p JOIN code_reviews r ON r.user_id=p.uid
 JOIN programming_languages l ON l.id=r.language_id
 WHERE r.status='completed' AND r.completed_at>=((p.today-364)::timestamp AT TIME ZONE 'UTC')
 AND r.completed_at<=p.as_of AND l.slug IN ('python','go','javascript') GROUP BY 1
), daily AS (
 SELECT d.day,coalesce(a.attempts,0) AS attempts,coalesce(a.accepted,0) AS accepted,
 coalesce(r.reviews,0) AS reviews,coalesce(a.attempts,0)+coalesce(r.reviews,0) AS activity_count
 FROM days d LEFT JOIN attempts a USING(day) LEFT JOIN reviews r USING(day)
), active AS (
 SELECT day,day-(row_number() OVER(ORDER BY day))::int AS island FROM daily WHERE activity_count>0
), streaks AS (
 SELECT count(*) AS length,max(day) AS last_day FROM active GROUP BY island
)
SELECT jsonb_build_object(
 'window',jsonb_build_object('days',365,'timezone','UTC','from',p.today-364,'through',p.today),
 'summary',jsonb_build_object('total_activity',(SELECT sum(activity_count) FROM daily),
 'active_days',(SELECT count(*) FROM active),
 'graded_attempts',(SELECT sum(attempts) FROM daily),'accepted_attempts',(SELECT sum(accepted) FROM daily),
 'completed_reviews',(SELECT sum(reviews) FROM daily),
 'current_streak',coalesce((SELECT max(length) FROM streaks WHERE last_day>=p.today-1),0),
 'longest_streak',coalesce((SELECT max(length) FROM streaks),0)),
 'daily',(SELECT jsonb_agg(to_jsonb(d)||jsonb_build_object('level',CASE
 WHEN activity_count=0 THEN 0 WHEN activity_count=1 THEN 1 WHEN activity_count<=3 THEN 2
 WHEN activity_count<=6 THEN 3 ELSE 4 END) ORDER BY day) FROM daily d)
) FROM bounds p
WHERE NOT EXISTS(SELECT 1 FROM practice_sessions s WHERE s.user_id=p.uid AND s.mode='strict' AND s.status='active' AND (s.expires_at IS NULL OR s.expires_at>p.as_of));
