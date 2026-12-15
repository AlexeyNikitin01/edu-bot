INSERT INTO users (tg_user_id, chat_id, first_name) VALUES
    (21, 21, 'Учащийся'),
    (22, 22, 'Другой учащийся');

INSERT INTO tags (id, tag) VALUES
    (101, 'Основы Go'),
    (102, 'Практика');

INSERT INTO questions (id, question, tag_id, is_task) VALUES
    (201, 'Что такое срез?', 101, false),
    (202, 'Что такое массив?', 101, false),
    (203, 'ЗАДАЧА: сумма элементов', 102, true);

INSERT INTO answers (question_id, answer, is_correct) VALUES
    (201, 'Представление последовательности элементов', true),
    (201, 'Одно целое число', false),
    (202, 'Последовательность элементов фиксированной длины', true),
    (203, 'Сложить элементы в цикле', true);

INSERT INTO users_questions (question_id, user_id, time_repeat, total_serial, total_correct) VALUES
    (201, 21, CURRENT_TIMESTAMP - INTERVAL '1 hour', 2, 2),
    (202, 21, CURRENT_TIMESTAMP + INTERVAL '1 hour', 0, 0),
    (203, 21, CURRENT_TIMESTAMP - INTERVAL '1 hour', 0, 0),
    (201, 22, CURRENT_TIMESTAMP - INTERVAL '1 hour', 0, 0);
