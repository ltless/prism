import fs from 'node:fs';
import path from 'node:path';

const GO_API_URL = process.env.GO_API_URL || "http://localhost:8080";
const BASE_URL = process.env.E2E_BASE_URL || "http://localhost:3000";
const AUTH_STATE_PATH = path.resolve(__dirname, ".auth/user.json");

async function login(password: string) {
  return fetch(`${GO_API_URL}/api/v1/auth/login`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ username: "e2euser", password }),
  });
}

// completeSetup marks setup complete so the "login -> dashboard" specs land on
// /dashboard instead of /setup (fresh DB), and returns the auth cookie token.
async function completeSetup(res: Response) {
  const setCookie = res.headers.get("set-cookie");
  if (!res.ok || !setCookie) {
    console.warn("  e2euser login failed, setup not marked complete");
    return null;
  }
  const token = setCookie.split(";")[0];
  await fetch(`${GO_API_URL}/api/v1/users/me/setup-complete`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      Cookie: token,
    },
    body: "{}",
  });
  return token;
}

function writeAuthState(token: string) {
  const [name, ...valueParts] = token.split("=");
  const hostname = new URL(BASE_URL).hostname;
  fs.mkdirSync(path.dirname(AUTH_STATE_PATH), { recursive: true });
  fs.writeFileSync(
    AUTH_STATE_PATH,
    JSON.stringify({
      cookies: [
        {
          name,
          value: valueParts.join("="),
          domain: hostname,
          path: "/",
          expires: -1,
          httpOnly: true,
          secure: false,
          sameSite: "Lax",
        },
      ],
      origins: [],
    }, null, 2),
  );
}

async function globalSetup() {
  // Register e2e user via Go API (handles user creation + dedup)
  const password = "testpass123";

  // Try logging in first: registering an existing user still consumes the
  // register rate-limit budget. Only register when the account is missing.
  let loginRes = await login(password);
  if (loginRes.ok) {
    console.log("  e2euser already exists, skipping");
  } else if (loginRes.status === 401) {
    const res = await fetch(`${GO_API_URL}/api/v1/auth/register`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        username: "e2euser",
        password,
        invite_code: process.env.REGISTRATION_INVITE_CODE || "",
      }),
    });
    if (res.ok) {
      console.log("  Seeded e2euser");
    } else if (res.status === 409) {
      console.log("  e2euser already exists, skipping");
    } else {
      console.warn("  Failed to seed e2euser:", await res.text());
    }
    loginRes = await login(password);
  } else {
    console.warn("  e2euser login failed, setup may not be complete");
  }

  const token = await completeSetup(loginRes);
  if (!token) {
    throw new Error("E2E global setup could not authenticate e2euser");
  }
  // Store the authenticated session once so the suite shares one login
  // instead of hitting the per-IP auth rate limit from every spec.
  writeAuthState(token);
}

export default globalSetup;
