package com.dzshzx.zeta.probe;

import android.app.Activity;
import android.os.Bundle;
import android.text.InputType;
import android.view.Gravity;
import android.view.View;
import android.view.WindowManager;
import android.widget.EditText;
import android.widget.TextView;

/** 不该被截屏的两种界面：zeta-probe://secure 是不许截屏的窗口，zeta-probe://password 是焦点在密码框里。 */
public class SecretActivity extends Activity {
    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        boolean password = "password".equals(getIntent().getData().getHost());
        TextView view = password ? new EditText(this) : new TextView(this);
        view.setTextSize(28);
        view.setGravity(Gravity.CENTER);
        if (password) {
            view.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_PASSWORD);
            view.setHint("probe password");
        } else {
            getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
            view.setText("probe secure page");
        }
        setContentView((View) view);
        view.requestFocus();
    }
}
