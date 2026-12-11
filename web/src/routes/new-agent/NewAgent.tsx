import { Navigate } from "react-router";

/** NewAgent opens the first run's flow at step 2, the job, for another agent. */
export function NewAgent() {
  return <Navigate to="/welcome/2" replace />;
}
