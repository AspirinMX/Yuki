use std::cell::RefCell;
use std::collections::{HashMap, HashSet};
use std::io::{Read, Write};
use std::rc::Rc;
use std::sync::{Arc, Mutex};

use anyhow::{Context, Result, ensure};
use deno_core::{OpState, op2};
use deno_error::JsErrorBox;
use serde::{Deserialize, Serialize, de::DeserializeOwned};
use tokio::io::{AsyncRead, AsyncReadExt, AsyncWrite, AsyncWriteExt};
use tokio::sync::oneshot;

use crate::runtime::ExecOutcome;

const MAX_FRAME: usize = 8 * 1024 * 1024;
const MAX_CALLS: u32 = 64;
const MAX_ARGUMENTS: usize = 128 * 1024;

#[derive(Deserialize, Serialize)]
pub struct ChildProgram {
    pub code: String,
    pub tool_names: Vec<String>,
}

#[derive(Deserialize, Serialize)]
pub enum ChildOutput {
    Call {
        call_id: u32,
        name: String,
        arguments_json: String,
    },
    Finish(ExecOutcome),
}

#[derive(Deserialize, Serialize)]
pub struct ToolReply {
    pub call_id: u32,
    pub value_json: String,
    pub error: String,
}

pub async fn read_frame<T: DeserializeOwned>(reader: &mut (impl AsyncRead + Unpin)) -> Result<T> {
    let size = reader.read_u32().await? as usize;
    ensure!(
        size <= MAX_FRAME,
        "JavaScript program frame exceeds size limit"
    );
    let mut bytes = vec![0; size];
    reader.read_exact(&mut bytes).await?;
    Ok(serde_json::from_slice(&bytes)?)
}

pub async fn write_frame(
    writer: &mut (impl AsyncWrite + Unpin),
    value: &impl Serialize,
) -> Result<()> {
    let bytes = serde_json::to_vec(value)?;
    ensure!(
        bytes.len() <= MAX_FRAME,
        "JavaScript program frame exceeds size limit"
    );
    writer.write_u32(bytes.len() as u32).await?;
    writer.write_all(&bytes).await?;
    Ok(())
}

pub fn read_blocking<T: DeserializeOwned>(reader: &mut impl Read) -> Result<T> {
    let mut length = [0; 4];
    reader.read_exact(&mut length)?;
    let size = u32::from_be_bytes(length) as usize;
    ensure!(
        size <= MAX_FRAME,
        "JavaScript program frame exceeds size limit"
    );
    let mut bytes = vec![0; size];
    reader.read_exact(&mut bytes)?;
    Ok(serde_json::from_slice(&bytes)?)
}

pub fn write_blocking(value: &ChildOutput) -> Result<()> {
    let bytes = serde_json::to_vec(value)?;
    ensure!(
        bytes.len() <= MAX_FRAME,
        "JavaScript program frame exceeds size limit"
    );
    let mut writer = std::io::stdout().lock();
    writer.write_all(&(bytes.len() as u32).to_be_bytes())?;
    writer.write_all(&bytes)?;
    writer.flush()?;
    Ok(())
}

#[derive(Default)]
struct Responses {
    closed: bool,
    pending: HashMap<u32, oneshot::Sender<ToolReply>>,
}

pub struct ToolBridge {
    names: HashSet<String>,
    next: u32,
    responses: Arc<Mutex<Responses>>,
}

impl ToolBridge {
    pub fn new(mut input: std::io::Stdin, names: &[String]) -> Result<Self> {
        let responses = Arc::new(Mutex::new(Responses::default()));
        let pending = responses.clone();
        std::thread::Builder::new()
            .name("yuki-tool-responses".into())
            .spawn(move || {
                while let Ok(reply) = read_blocking::<ToolReply>(&mut input) {
                    if let Some(response) = pending.lock().unwrap().pending.remove(&reply.call_id) {
                        let _ = response.send(reply);
                    }
                }
                let mut pending = pending.lock().unwrap();
                pending.closed = true;
                pending.pending.clear();
            })?;
        Ok(Self {
            names: names.iter().cloned().collect(),
            next: 1,
            responses,
        })
    }

    fn call(
        &mut self,
        name: String,
        arguments_json: String,
    ) -> Result<oneshot::Receiver<ToolReply>> {
        ensure!(
            self.names.contains(&name),
            "Tool is not available to this program"
        );
        ensure!(self.next <= MAX_CALLS, "Program tool call limit exceeded");
        ensure!(
            arguments_json.len() <= MAX_ARGUMENTS,
            "Tool arguments exceed size limit"
        );
        let call_id = self.next;
        self.next += 1;
        let (sender, receiver) = oneshot::channel();
        {
            let mut responses = self.responses.lock().unwrap();
            ensure!(!responses.closed, "Tool connection is closed");
            responses.pending.insert(call_id, sender);
        }
        write_blocking(&ChildOutput::Call {
            call_id,
            name,
            arguments_json,
        })?;
        Ok(receiver)
    }
}

#[op2]
#[serde]
pub fn op_program_tool_names(state: &mut OpState) -> Option<Vec<String>> {
    state.try_borrow::<ToolBridge>().map(|bridge| {
        let mut names: Vec<_> = bridge.names.iter().cloned().collect();
        names.sort_unstable();
        names
    })
}

#[op2]
#[string]
pub async fn op_program_tool(
    state: Rc<RefCell<OpState>>,
    #[string] name: String,
    #[string] arguments_json: String,
) -> Result<String, JsErrorBox> {
    let reply = state
        .borrow_mut()
        .try_borrow_mut::<ToolBridge>()
        .context("Program tools are disabled")
        .and_then(|bridge| bridge.call(name, arguments_json))
        .map_err(|error| JsErrorBox::generic(error.to_string()))?;
    let reply = reply
        .await
        .map_err(|_| JsErrorBox::generic("Tool connection is closed"))?;
    if !reply.error.is_empty() {
        return Err(JsErrorBox::generic(reply.error));
    }
    Ok(reply.value_json)
}
