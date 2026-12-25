import { useMutation } from "@tanstack/react-query";
import { useNavigate } from "react-router";
import { api, ApiError } from "../../api/client";
import { AuthCard, FormError, Hint } from "../../components/AuthCard";
import { Field } from "../../components/Field";
import { Button } from "../../components/ui/button";

const messages: Record<string, string> = {
  // the same words for a wrong email or a wrong password, as the server answers
  bad_credentials: "That email and password don't match.",
  throttled: "Too many tries from here. Wait 15 minutes, then try again.",
};

/** SignIn is the one owner account's sign-in (design/web-r11/signin.html; POST /api/auth/sign-in). */
export function SignIn() {
  const navigate = useNavigate();
  const signIn = useMutation({
    mutationFn: (body: { email: string; password: string }) =>
      api("/api/auth/sign-in", { method: "POST", body: JSON.stringify(body) }),
    onSuccess: () => navigate("/", { replace: true }),
  });
  const err = signIn.error instanceof ApiError ? signIn.error : null;

  return (
    <AuthCard
      title="Sign in to your agents"
      sub="One owner account. You stay signed in on this device for 30 days."
      onSubmit={(e) => {
        e.preventDefault();
        const f = new FormData(e.currentTarget);
        signIn.mutate({ email: String(f.get("email")), password: String(f.get("password")) });
      }}
    >
      <Field id="email" label="Email" type="email" autoComplete="username" required error={err?.fields.email} />
      <Field
        id="password"
        label="Password"
        type="password"
        autoComplete="current-password"
        required
        error={err?.fields.password}
      />
      {signIn.isError && !err?.fields.email && !err?.fields.password && (
        <FormError>{messages[err?.code ?? ""] ?? "Something went wrong. Try again."}</FormError>
      )}
      <Button type="submit" variant="primary" size="lg" disabled={signIn.isPending}>
        Sign in
      </Button>
      <Hint>
        Forgot it? On the server, run <code>outreach reset-password</code>. There is no reset email, so nobody
        else can take over your agents from a mailbox.
      </Hint>
    </AuthCard>
  );
}
