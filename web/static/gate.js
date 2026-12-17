"use strict";

(() => {
  const { mode, prefix } = document.body.dataset;
  const registration = mode === "register";
  const button = document.getElementById("action");
  const status = document.getElementById("status");
  const rd = new URLSearchParams(location.search).get("rd") || "/";
  const fragment = registration ? "" : location.hash;
  let token = registration ? location.hash.slice(1) : "";

  if (registration && location.hash) {
    history.replaceState(null, "", location.pathname + location.search);
  }

  const decode = value => Uint8Array.from(atob(value.replace(/-/g, "+").replace(/_/g, "/")), ch => ch.charCodeAt(0));
  const encode = buffer => btoa(Array.from(new Uint8Array(buffer), byte => String.fromCharCode(byte)).join(""))
    .replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");

  function options(json) {
    const parse = registration ? PublicKeyCredential.parseCreationOptionsFromJSON : PublicKeyCredential.parseRequestOptionsFromJSON;
    if (parse) return parse.call(PublicKeyCredential, json);
    json.challenge = decode(json.challenge);
    if (registration) json.user.id = decode(json.user.id);
    for (const descriptor of json.excludeCredentials || json.allowCredentials || []) descriptor.id = decode(descriptor.id);
    return json;
  }

  function serialize(credential) {
    if (credential.toJSON) return credential.toJSON();
    const response = credential.response;
    const result = { clientDataJSON: encode(response.clientDataJSON) };
    if (registration) {
      result.attestationObject = encode(response.attestationObject);
      if (response.getTransports) result.transports = response.getTransports();
    } else {
      result.authenticatorData = encode(response.authenticatorData);
      result.signature = encode(response.signature);
      result.userHandle = response.userHandle ? encode(response.userHandle) : null;
    }
    return { id: credential.id, rawId: encode(credential.rawId), type: credential.type,
      authenticatorAttachment: credential.authenticatorAttachment, clientExtensionResults: credential.getClientExtensionResults(), response: result };
  }

  async function post(step, body, ceremony) {
    const headers = { "Content-Type": "application/json" };
    if (ceremony) headers["X-WLatch-Ceremony"] = ceremony;
    const response = await fetch(prefix + "/" + mode + "/" + step, {
      method: "POST", credentials: "same-origin", cache: "no-store",
      headers, body: JSON.stringify(body),
    });
    if (response.status === 429) throw new Error("요청이 많습니다. 잠시 후 다시 시도하세요.");
    if (response.status >= 500) throw new Error("인증 서비스에 연결할 수 없습니다. 잠시 후 다시 시도하세요.");
    if (!response.ok) throw new Error(registration
      ? "등록할 수 없습니다. 초대 링크가 유효한지 확인하세요."
      : "로그인할 수 없습니다. 패스키를 확인하고 다시 시도하세요.");
    const data = await response.json();
    if (step === "begin") data.ceremony = response.headers.get("X-WLatch-Ceremony");
    return data;
  }

  if (!window.PublicKeyCredential || !navigator.credentials || !window.isSecureContext) {
    status.textContent = "패스키를 지원하는 브라우저에서 보안 연결로 열어주세요.";
    return;
  }
  if (registration && !token) {
    status.textContent = "관리자에게 받은 초대 링크로 열어주세요.";
    return;
  }
  button.disabled = false;
  button.addEventListener("click", async () => {
    button.disabled = true;
    status.textContent = "기기의 패스키 안내를 따라주세요.";
    try {
      const begin = await post("begin", registration ? { token } : { rd });
      const publicKey = options(begin.publicKey);
      const credential = registration
        ? await navigator.credentials.create({ publicKey })
        : await navigator.credentials.get({ publicKey });
      const finish = await post("finish", serialize(credential), begin.ceremony);
      token = "";
      const target = new URL(finish.redirect, location.origin);
      if (fragment) target.hash = fragment;
      location.replace(target.origin === location.origin ? target.href : "/");
    } catch (error) {
      status.textContent = error.name === "NotAllowedError"
        ? "본인 확인을 마치지 못했습니다. 다시 시도하세요."
        : error.name === "Error" ? error.message : "패스키를 사용할 수 없습니다. 기기 설정을 확인하세요.";
      button.disabled = false;
    }
  });
})();
