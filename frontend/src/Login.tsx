import { yupResolver } from "@hookform/resolvers/yup";
import cx from "classnames";
import { type FC, useState } from "react";
import { Button, Col, Form, Row } from "react-bootstrap";
import { useForm } from "react-hook-form";
import { Link, Navigate, useLocation } from "react-router-dom";
import { ROUTE_FORGOT_PASSWORD, ROUTE_REGISTER } from "src/constants/route";
import { getCredentialsSetting, getPlatformURL } from "src/utils/createClient";
import * as yup from "yup";

import "./App.scss";
import { useCurrentUser } from "./hooks";

const schema = yup.object({
  username: yup.string().required("Username is required"),
  password: yup.string().required("Password is required"),
});
type LoginFormData = yup.InferType<typeof schema>;

const Messages: Record<string, string> = {
  "password-reset": "Password successfully reset",
  "account-created": "Account successfully created",
};

// Only allow post-login redirects to a path on this origin. Anything else
// (absolute or protocol-relative URLs, javascript: and data: URLs) falls back to "/".
const getSafeRedirect = (redirect: string | null): string => {
  if (!redirect) return "/";

  try {
    const url = new URL(redirect, window.location.origin);
    if (url.origin !== window.location.origin) return "/";
    return `${url.pathname}${url.search}${url.hash}`;
  } catch {
    return "/";
  }
};

const Login: FC = () => {
  const [loading, setLoading] = useState(false);
  const location = useLocation();
  const [loginError, setLoginError] = useState("");
  const msg = new URLSearchParams(location.search).get("msg");
  const redirect = new URLSearchParams(location.search).get("redirect");
  const { isAuthenticated } = useCurrentUser();
  const {
    register,
    handleSubmit,
    formState: { errors },
  } = useForm<LoginFormData>({
    resolver: yupResolver(schema),
  });

  if (isAuthenticated) return <Navigate to="/" replace />;

  const onSubmit = async (formData: LoginFormData) => {
    setLoading(true);

    const body = new FormData();
    body.append("username", formData.username);
    body.append("password", formData.password);

    const res = await fetch(`${getPlatformURL()}login`, {
      method: "POST",
      body,
      credentials: getCredentialsSetting(),
    }).finally(() => setLoading(false));

    if (res.ok) window.location.replace(getSafeRedirect(redirect));
    else setLoginError("Access denied");
  };

  return (
    <div className="LoginPrompt">
      <Form
        className="align-self-center col-4 mx-auto"
        onSubmit={handleSubmit(onSubmit)}
      >
        <Form.Floating>
          <Form.Control
            className={cx({ "is-invalid": errors?.username })}
            placeholder="Username"
            {...register("username")}
          />
          <Form.Label>Username</Form.Label>
          <div className="invalid-feedback text-end">
            {errors?.username?.message}
          </div>
        </Form.Floating>
        <Form.Floating className="my-3">
          <Form.Control
            type="password"
            className={cx({ "is-invalid": errors?.password })}
            placeholder="Password"
            {...register("password")}
          />
          <Form.Label>Password</Form.Label>
          <div className="invalid-feedback text-end">
            {errors?.password?.message}
          </div>
        </Form.Floating>
        <Row>
          <Col xs={9}>
            <div>
              <Link to={ROUTE_REGISTER}>
                <small>Register</small>
              </Link>
            </div>
            <div>
              <Link to={ROUTE_FORGOT_PASSWORD}>
                <small>Forgot Password</small>
              </Link>
            </div>
          </Col>
          <Col xs={3} className="d-flex justify-content-end">
            <div>
              <Button type="submit" className="login-button" disabled={loading}>
                Login
              </Button>
            </div>
          </Col>
        </Row>
        <Row>
          <p className="col text-end text-danger">{loginError}</p>
        </Row>
        <Row>
          <p className="col text-end text-success">
            {Messages[msg ?? ""] ?? ""}
          </p>
        </Row>
      </Form>
    </div>
  );
};

export default Login;
