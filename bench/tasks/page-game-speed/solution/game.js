// Bounce: a ball, a paddle and a score.
const canvas = document.getElementById("game");
const ctx = canvas.getContext("2d");
const scoreText = document.getElementById("score");

const SPEED = 4; // pixels the ball moves each frame
const PADDLE_W = 80;
const PADDLE_H = 10;

let ball = { x: canvas.width / 2, y: canvas.height / 2, dx: SPEED, dy: -SPEED, r: 7 };
let paddle = { x: (canvas.width - PADDLE_W) / 2 };
let keys = {};
let score = 0;

addEventListener("keydown", (e) => { keys[e.key] = true; });
addEventListener("keyup", (e) => { keys[e.key] = false; });

function step() {
  if (keys.ArrowLeft) paddle.x = Math.max(0, paddle.x - 6);
  if (keys.ArrowRight) paddle.x = Math.min(canvas.width - PADDLE_W, paddle.x + 6);
  ball.x += ball.dx;
  ball.y += ball.dy;
  if (ball.x < ball.r || ball.x > canvas.width - ball.r) ball.dx = -ball.dx;
  if (ball.y < ball.r) ball.dy = -ball.dy;
  const top = canvas.height - PADDLE_H - ball.r;
  if (ball.y > top && ball.x > paddle.x && ball.x < paddle.x + PADDLE_W) {
    ball.dy = -Math.abs(ball.dy);
    score++;
  } else if (ball.y > canvas.height + ball.r) {
    ball = { x: canvas.width / 2, y: canvas.height / 2, dx: SPEED, dy: -SPEED, r: 7 };
    score = 0;
  }
}

function draw() {
  ctx.clearRect(0, 0, canvas.width, canvas.height);
  ctx.fillStyle = "#f5c542";
  ctx.beginPath();
  ctx.arc(ball.x, ball.y, ball.r, 0, Math.PI * 2);
  ctx.fill();
  ctx.fillStyle = "#4fc3f7";
  ctx.fillRect(paddle.x, canvas.height - PADDLE_H, PADDLE_W, PADDLE_H);
  scoreText.textContent = "Score: " + score;
}

function frame() {
  step();
  draw();
  requestAnimationFrame(frame);
}
requestAnimationFrame(frame);
