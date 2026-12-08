use serde_json::Value;
use std::fs;
use std::io::Write;
use std::path::{Path, PathBuf};
use std::sync::mpsc;
use tauri::Manager;
use tauri_plugin_dialog::DialogExt;

const PLAN_FILE_NAME: &str = "plan.json";

pub fn validate_plan_json(contents: &str) -> Result<(), String> {
    let parsed: Value =
        serde_json::from_str(contents).map_err(|err| format!("Invalid JSON: {err}"))?;
    let outposts = parsed
        .get("outposts")
        .and_then(|v| v.as_array())
        .ok_or_else(|| "Plan JSON must contain an outposts array".to_string())?;
    if outposts.is_empty() {
        return Err("Plan JSON must contain a non-empty outposts array".to_string());
    }
    Ok(())
}

pub fn read_plan_from_dir(dir: &Path) -> Result<Option<String>, String> {
    let path = dir.join(PLAN_FILE_NAME);
    match fs::read_to_string(&path) {
        Ok(contents) => {
            validate_plan_json(&contents)?;
            Ok(Some(contents))
        }
        Err(err) if err.kind() == std::io::ErrorKind::NotFound => Ok(None),
        Err(err) => Err(format!("Failed to read plan file: {err}")),
    }
}

pub fn write_plan_to_dir(dir: &Path, contents: &str) -> Result<(), String> {
    validate_plan_json(contents)?;
    fs::create_dir_all(dir).map_err(|err| format!("Failed to create app data directory: {err}"))?;

    let tmp_path = dir.join(format!("plan.json.tmp.{}", std::process::id()));
    let write_res = (|| -> std::io::Result<()> {
        let mut file = fs::File::create(&tmp_path)?;
        file.write_all(contents.as_bytes())?;
        file.sync_all()?;
        Ok(())
    })();

    if let Err(err) = write_res {
        let _ = fs::remove_file(&tmp_path);
        return Err(format!("Failed to write temp plan file: {err}"));
    }

    let target = dir.join(PLAN_FILE_NAME);
    if let Err(err) = fs::rename(&tmp_path, &target) {
        let _ = fs::remove_file(&target);
        if let Err(retry_err) = fs::rename(&tmp_path, &target) {
            let _ = fs::remove_file(&tmp_path);
            return Err(format!("Failed to replace plan file: {err} / {retry_err}"));
        }
    }

    Ok(())
}

fn app_data_dir(app: &tauri::AppHandle) -> Result<PathBuf, String> {
    app.path()
        .app_data_dir()
        .map_err(|err| format!("Failed to resolve app data directory: {err}"))
}

#[tauri::command]
fn load_saved_plan(app: tauri::AppHandle) -> Result<Option<String>, String> {
    let dir = app_data_dir(&app)?;
    read_plan_from_dir(&dir)
}

#[tauri::command]
fn save_plan(app: tauri::AppHandle, contents: String) -> Result<(), String> {
    let dir = app_data_dir(&app)?;
    write_plan_to_dir(&dir, &contents)
}

#[tauri::command]
async fn save_blueprint_json(
    app: tauri::AppHandle,
    suggested_name: String,
    contents: String,
) -> Result<Option<String>, String> {
    tauri::async_runtime::spawn_blocking(move || {
        let (tx, rx) = mpsc::channel();
        app.dialog()
            .file()
            .set_file_name(&suggested_name)
            .add_filter("JSON Blueprint", &["json"])
            .save_file(move |file_path| {
                let _ = tx.send(file_path);
            });

        let selected = rx
            .recv()
            .map_err(|err| format!("Dialog channel failed: {err}"))?;
        let Some(file_path) = selected else {
            return Ok(None);
        };

        let path = file_path
            .into_path()
            .map_err(|err| format!("Invalid save path: {err}"))?;
        fs::write(&path, contents.as_bytes())
            .map_err(|err| format!("Failed to write blueprint file: {err}"))?;
        Ok(Some(path.display().to_string()))
    })
    .await
    .map_err(|err| format!("Save task failed: {err}"))?
}

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    tauri::Builder::default()
        .plugin(tauri_plugin_dialog::init())
        .invoke_handler(tauri::generate_handler![
            load_saved_plan,
            save_plan,
            save_blueprint_json
        ])
        .run(tauri::generate_context!())
        .expect("error while running Satisplanner desktop application");
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::time::{SystemTime, UNIX_EPOCH};

    fn temp_dir(label: &str) -> PathBuf {
        let nanos = SystemTime::now()
            .duration_since(UNIX_EPOCH)
            .expect("system time before unix epoch")
            .as_nanos();
        let dir = std::env::temp_dir().join(format!(
            "satisplanner_test_{label}_{}_{}",
            std::process::id(),
            nanos
        ));
        fs::create_dir_all(&dir).expect("create temp dir");
        dir
    }

    #[test]
    fn roundtrips_valid_plan_in_dir() {
        let dir = temp_dir("roundtrip");
        assert_eq!(read_plan_from_dir(&dir).unwrap(), None);

        let payload = r#"{"version":1,"activeOutpostId":"o1","outposts":[{"id":"o1","name":"Main"}]}"#;
        write_plan_to_dir(&dir, payload).unwrap();
        assert_eq!(read_plan_from_dir(&dir).unwrap().as_deref(), Some(payload));

        let _ = fs::remove_dir_all(&dir);
    }

    #[test]
    fn rejects_invalid_or_empty_outposts_plan() {
        let dir = temp_dir("invalid");
        assert!(write_plan_to_dir(&dir, "not json").is_err());
        assert!(write_plan_to_dir(&dir, r#"{"outposts":[]}"#).is_err());
        assert_eq!(read_plan_from_dir(&dir).unwrap(), None);
        let _ = fs::remove_dir_all(&dir);
    }
}
